package notify

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// newDigestEnv is a dispatcher test env whose digests list times in UTC and
// link to a public URL.
func newDigestEnv(t *testing.T) *dispEnv {
	t.Helper()
	e := newDispEnv(t)
	e.d.loc = time.UTC
	e.d.SetPublicURL("https://mon.example.com/")
	return e
}

// addDigestChannel adds an enabled "fake" channel with the given digest_sec.
func (e *dispEnv) addDigestChannel(name string, sec int) int64 {
	e.t.Helper()
	id := e.addChannel(name, true, "info")
	e.setDigest(id, sec)
	return id
}

// setDigest changes a channel's digest_sec, as an edit in the panel would.
func (e *dispEnv) setDigest(id int64, sec int) {
	e.t.Helper()
	c, err := e.st.GetChannel(context.Background(), id)
	if err != nil {
		e.t.Fatalf("get channel: %v", err)
	}
	c.DigestSec = sec
	if err := e.st.UpdateChannel(context.Background(), c); err != nil {
		e.t.Fatalf("update channel: %v", err)
	}
}

// folded receives a value each time a worker folds a message into a digest
// or a rate-limit summary, or holds one for the next window. Call it before
// the first Send.
func (e *dispEnv) folded() <-chan struct{} {
	ch := make(chan struct{}, 1000)
	e.d.afterSuppress = func() { ch <- struct{}{} }
	return ch
}

func TestDigestMergesNonCriticalAlerts(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 300)
	t0 := e.clk.Now()
	at := func(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "Disk almost full: nas (/data)", Device: "nas", At: at(3), AlertID: 1})
	e.d.Send([]int64{a}, Message{Event: EventResolved, Severity: "warning", Title: "High CPU usage: web-1", Device: "web-1", At: at(1), AlertID: 2})
	e.d.Send([]int64{a}, Message{Event: EventRepeat, Severity: "info", Title: "Probe failed: api", Device: "hub", At: at(2), AlertID: 3})
	e.d.Send([]int64{a}, Message{Event: EventEscalated, Severity: "warning", Title: "WAN down: gw", Device: "gw", At: at(4), AlertID: 4})
	for i := 0; i < 4; i++ {
		recv(t, folded)
	}
	if d := recv(t, e.clk.afters); d != 5*time.Minute {
		t.Fatalf("digest timer = %v, want 5m", d)
	}

	// Critical alerts with their recovery and escalation, security events
	// and reports go out at once, on their own.
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "Device offline: db", AlertID: 5})
	e.d.Send([]int64{a}, Message{Event: EventResolved, Severity: "critical", Title: "Device offline: db", AlertID: 5})
	e.d.Send([]int64{a}, Message{Event: EventEscalated, Severity: "critical", Title: "Device offline: db", AlertID: 5})
	e.d.Security("Login locked", "x")
	e.d.Send([]int64{a}, Message{Event: EventReport, Severity: "info", Title: "Weekly report"})
	for _, want := range []string{EventFired, EventResolved, EventEscalated, EventSecurity, EventReport} {
		if c := recv(t, e.fake.calls); c.Msg.Event != want || c.Msg.Event == EventDigest {
			t.Fatalf("immediate send = %+v, want event %s", c.Msg, want)
		}
	}
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("a merged alert was sent early: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}

	e.clk.Advance(5 * time.Minute)
	m := recv(t, e.fake.calls).Msg
	if m.Event != EventDigest || m.Severity != "warning" || m.Title != "4 alerts in the last 5 minutes" || m.AlertID != 0 ||
		m.URL != "https://mon.example.com/alerts" || !m.At.Equal(e.clk.Now()) {
		t.Fatalf("unexpected digest: %+v", m)
	}
	want := strings.Join([]string{
		"WARNING · High CPU usage: web-1 · web-1 · resolved · 08:01",
		"INFO · Probe failed: api · hub · firing · 08:02",
		"WARNING · Disk almost full: nas (/data) · nas · firing · 08:03",
		"WARNING · WAN down: gw · gw · firing · 08:04",
	}, "\n")
	if m.Body != want {
		t.Fatalf("body:\n%s\nwant:\n%s", m.Body, want)
	}
	if m.Subject() != "[DIGEST] 4 alerts in the last 5 minutes" {
		t.Fatalf("subject = %q", m.Subject())
	}
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("extra activity: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("merged alerts were audited as failures (%d rows)", n)
	}
}

// Merged alerts take no slot of the per-minute budget, and the digest
// follows install.locale.
func TestDigestInChineseListsTwenty(t *testing.T) {
	e := newDigestEnv(t)
	e.d.SetPublicURL("")
	if err := e.st.SetSetting(context.Background(), store.InstallLocaleKey, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	folded := e.folded()
	a := e.addDigestChannel("a", 60)
	t0 := e.clk.Now()
	for i := 1; i <= 25; i++ {
		e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: fmt.Sprintf("alert %02d", i), Device: "nas", At: t0.Add(time.Duration(i) * time.Second)})
	}
	for i := 0; i < 25; i++ {
		recv(t, folded)
	}
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("digest timer = %v, want 1m", d)
	}
	e.clk.Advance(time.Minute)
	m := recv(t, e.fake.calls).Msg
	lines := strings.Split(m.Body, "\n")
	if m.Title != "最近 1 分钟内 25 条告警" || m.Subject() != "[摘要] 最近 1 分钟内 25 条告警" || m.URL != "" || len(lines) != 21 {
		t.Fatalf("unexpected digest: %+v", m)
	}
	if lines[0] != "警告 · alert 01 · nas · 触发 · 08:00" || lines[19] != "警告 · alert 20 · nas · 触发 · 08:00" || lines[20] != "另有 5 条" {
		t.Fatalf("lines: %q", lines)
	}
}

func TestDigestKeepsItsTimerWhenTheSettingChanges(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 300)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "one"})
	recv(t, folded)
	if d := recv(t, e.clk.afters); d != 5*time.Minute {
		t.Fatalf("digest timer = %v, want 5m", d)
	}

	e.clk.Advance(time.Minute)
	e.setDigest(a, 1800) // a longer period: the open digest keeps its timer
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "two"})
	recv(t, folded)
	e.setDigest(a, 0) // off: new alerts go out at once; the open digest still waits
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "three"})
	if c := recv(t, e.fake.calls); c.Msg.Title != "three" || c.Msg.Event != EventFired {
		t.Fatalf("unexpected call: %+v", c.Msg)
	}
	if len(e.clk.afters) != 0 {
		t.Fatalf("the setting change started another timer (%d)", len(e.clk.afters))
	}

	e.clk.Advance(4 * time.Minute)
	if m := recv(t, e.fake.calls).Msg; m.Event != EventDigest || m.Title != "2 alerts in the last 5 minutes" {
		t.Fatalf("unexpected digest: %+v", m)
	}
}

// A digest takes one slot; when its window is full it waits for the next.
func TestDigestTakesOneSlotAndWaitsForRoom(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 60)
	crit := Message{Event: EventFired, Severity: "critical", Title: "c"}

	e.d.Send([]int64{a}, crit) // opens the window at t0
	recv(t, e.fake.calls)
	e.clk.Advance(10 * time.Second)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "w"})
	recv(t, folded)
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("digest timer = %v, want 1m", d) // due at t0+70s
	}

	e.clk.Advance(55 * time.Second) // t0+65s: the next message opens a new window
	for i := 0; i < ratePerMinute; i++ {
		e.d.Send([]int64{a}, crit)
	}
	for i := 0; i < ratePerMinute; i++ {
		recv(t, e.fake.calls)
	}

	e.clk.Advance(5 * time.Second) // t0+70s: the digest is due but the window is full
	recv(t, folded)                // held
	if d := recv(t, e.clk.afters); d != 55*time.Second {
		t.Fatalf("hold timer = %v, want 55s", d)
	}
	if len(e.fake.calls) != 0 {
		t.Fatal("the digest was sent over the per-minute budget")
	}

	e.clk.Advance(55 * time.Second)
	if m := recv(t, e.fake.calls).Msg; m.Event != EventDigest || m.Title != "1 alert in the last minute" {
		t.Fatalf("unexpected digest: %+v", m)
	}
}

func TestFailedDigestIsAuditedAndNotSentElsewhere(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 60)
	e.addChannel("b", true, "info") // a fallback for ordinary messages
	e.setFail("a", -1)

	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "w"})
	recv(t, folded)
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("digest timer = %v, want 1m", d)
	}
	e.clk.Advance(time.Minute)
	for _, wait := range []time.Duration{2 * time.Second, 8 * time.Second, 30 * time.Second} {
		if c := recv(t, e.fake.calls); c.Name != "a" || c.Msg.Event != EventDigest {
			t.Fatalf("attempt: %+v", c)
		}
		if d := recv(t, e.clk.afters); d != wait {
			t.Fatalf("backoff = %v, want %v", d, wait)
		}
		e.clk.Advance(wait)
	}
	if c := recv(t, e.fake.calls); c.Name != "a" || c.Msg.Event != EventDigest {
		t.Fatalf("last attempt: %+v", c)
	}

	// The worker is sequential: once a later message has gone through a,
	// the digest's outcome has been recorded.
	e.setFail("a", 0)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "sync"})
	if c := recv(t, e.fake.calls); c.Name != "a" || c.Msg.Title != "sync" {
		t.Fatalf("unexpected call: %+v", c)
	}
	if n := e.auditCount("notify.failed"); n != 1 {
		t.Fatalf("notify.failed audited %d times, want 1", n)
	}
	var detail string
	if err := e.st.Reader().QueryRow(`SELECT detail FROM audit_log WHERE action = 'notify.failed'`).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail, `"event":"digest"`) || !strings.Contains(detail, `"fallback_channels":[]`) {
		t.Fatalf("audit detail = %s", detail)
	}
	if len(e.fake.calls) != 0 {
		t.Fatalf("the failed digest was sent elsewhere (%d calls)", len(e.fake.calls))
	}
}

func TestRateLimitSummaryListsTitles(t *testing.T) {
	for _, c := range []struct{ locale, title, more, footer string }{
		{"", "22 more alerts", "and 2 more", "Open the panel for details."},
		{"zh-CN", "另有 22 条告警", "另有 2 条", "详情请打开面板。"},
	} {
		t.Run("locale="+c.locale, func(t *testing.T) {
			e := newDispEnv(t)
			if c.locale != "" {
				if err := e.st.SetSetting(context.Background(), store.InstallLocaleKey, c.locale); err != nil {
					t.Fatal(err)
				}
			}
			folded := e.folded()
			a := e.addChannel("a", true, "info")
			for i := 0; i < ratePerMinute; i++ {
				e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "x"})
			}
			for i := 0; i < ratePerMinute; i++ {
				recv(t, e.fake.calls)
			}
			for i := 1; i <= 22; i++ {
				e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: fmt.Sprintf("over %02d", i)})
			}
			for i := 0; i < 22; i++ {
				recv(t, folded)
			}
			if d := recv(t, e.clk.afters); d != time.Minute {
				t.Fatalf("summary timer = %v, want 1m", d)
			}
			e.clk.Advance(time.Minute)
			m := recv(t, e.fake.calls).Msg
			lines := strings.Split(m.Body, "\n")
			if m.Title != c.title || m.Event != EventFired || len(lines) != 23 ||
				lines[1] != "- over 01" || lines[20] != "- over 20" || lines[21] != c.more || lines[22] != c.footer {
				t.Fatalf("summary: %q / %q", m.Title, lines)
			}
		})
	}
}
