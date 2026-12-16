package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestReportSubjectIsTheTitle(t *testing.T) {
	m := Message{Event: EventReport, Severity: "info", Title: "Weekly report: ops (2027-02-22 – 2027-02-28)"}
	if got := m.Subject(); got != m.Title {
		t.Fatalf("report subject = %q, want the title", got)
	}
	if got := (Message{Event: EventFired, Severity: "warning", Title: "x"}).Subject(); got != "[WARNING] x" {
		t.Fatalf("alert subject changed: %q", got)
	}
	if got := (Message{Event: EventEscalated, Severity: "critical", Title: "x"}).Subject(); got != "[CRITICAL, escalated] x" {
		t.Fatalf("escalated subject changed: %q", got)
	}
}

func reportMessage() Message {
	return Message{
		Event: EventReport, Severity: "info", Title: "周报：ops（2027-02-22 – 2027-02-28）",
		Body: "设备数：3 · 全部设备\n告警：5 次", URL: "https://ovp.example.com/settings/reports/1/history?period=1803254400000",
		HTML: `<!DOCTYPE html><html lang="zh-CN"><body style="margin:0;"><p style="color:#111827;">周报 – a line that is long enough to need a soft line break in quoted-printable encoding, which wraps at 76 characters</p></body></html>`,
		At:   time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC),
	}
}

func TestBuildEmailMultipartAlternative(t *testing.T) {
	c := emailConfig{From: "ovp@example.com", To: []string{"ops@example.com", "boss@example.com"}}
	msg := reportMessage()
	raw := buildEmail(c, msg)

	if bytes.Contains(bytes.ReplaceAll(raw, []byte("\r\n"), nil), []byte("\n")) {
		t.Fatal("the message has a bare LF line ending")
	}
	for i, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 998 {
			t.Fatalf("line %d is %d bytes long", i, len(line))
		}
	}
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if err != nil || subject != msg.Title {
		t.Fatalf("subject = %q (%v)", subject, err)
	}
	mediaType, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" || params["boundary"] == "" {
		t.Fatalf("content type = %q (%v)", m.Header.Get("Content-Type"), err)
	}
	if m.Header.Get("Content-Transfer-Encoding") != "" {
		t.Fatalf("a multipart message has a top-level transfer encoding: %q", m.Header.Get("Content-Transfer-Encoding"))
	}

	mr := multipart.NewReader(m.Body, params["boundary"])
	want := []struct{ contentType, body string }{
		{"text/plain; charset=utf-8", msg.Text()},
		{"text/html; charset=utf-8", msg.HTML},
	}
	for i, w := range want {
		p, err := mr.NextPart() // decodes quoted-printable transparently
		if err != nil {
			t.Fatalf("part %d: %v", i, err)
		}
		if got := p.Header.Get("Content-Type"); got != w.contentType {
			t.Errorf("part %d content type = %q", i, got)
		}
		body, err := io.ReadAll(p)
		if err != nil {
			t.Fatal(err)
		}
		// Quoted-printable text mode writes line breaks as CRLF.
		if got := strings.ReplaceAll(string(body), "\r\n", "\n"); got != w.body {
			t.Errorf("part %d body =\n%q\nwant\n%q", i, got, w.body)
		}
	}
	if _, err := mr.NextPart(); err != io.EOF {
		t.Fatalf("a third part or a broken end: %v", err)
	}
}

func TestBuildEmailWithoutHTMLIsPlainText(t *testing.T) {
	msg := reportMessage()
	msg.HTML = ""
	raw := string(buildEmail(emailConfig{From: "ovp@example.com", To: []string{"ops@example.com"}}, msg))
	if !strings.Contains(raw, "\r\nContent-Type: text/plain; charset=utf-8\r\n") || strings.Contains(raw, "multipart") {
		t.Fatalf("plain message:\n%s", raw)
	}
}

// The multipart branch keeps the header guards of the plain one (A4): the
// addresses are re-rendered from their parsed form and a line break in the
// title cannot start a new header.
func TestBuildEmailMultipartKeepsHeaderGuards(t *testing.T) {
	c := emailConfig{From: "运维 (note) <ovp@example.com>", To: []string{"Ops Team <ops@example.com>"}}
	msg := reportMessage()
	msg.Title = "Weekly report\r\nBcc: victim@example.com"
	raw := buildEmail(c, msg)
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Header.Get("Bcc"); got != "" {
		t.Fatalf("the title injected a header: Bcc: %q", got)
	}
	if subject, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject")); subject != "Weekly report  Bcc: victim@example.com" {
		t.Fatalf("subject = %q", subject)
	}
	if from := m.Header.Get("From"); from != headerAddr(c.From) || strings.Contains(from, "note") {
		t.Fatalf("From = %q, want the re-rendered %q", from, headerAddr(c.From))
	}
	if to := m.Header.Get("To"); to != `"Ops Team" <ops@example.com>` {
		t.Fatalf("To = %q", to)
	}
}

// The HTML part cannot end the multipart body early or add a part: the
// boundary is checked against both encoded parts and drawn again on a clash.
func TestBuildEmailBoundaryNeverInContent(t *testing.T) {
	const clash = "clashclashclashclashclashclashclash"
	draws := []string{clash, "fresh-boundary-0123456789"}
	old := emailBoundary
	emailBoundary = func() string {
		b := draws[0]
		draws = draws[1:]
		return b
	}
	t.Cleanup(func() { emailBoundary = old })

	msg := reportMessage()
	msg.HTML = "<p>--" + clash + "</p>\n--" + clash + "--\n<p>end</p>"
	raw := buildEmail(emailConfig{From: "ovp@example.com", To: []string{"ops@example.com"}}, msg)
	if len(draws) != 0 {
		t.Fatalf("the clashing boundary was used; draws left: %v", draws)
	}
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || params["boundary"] != "fresh-boundary-0123456789" {
		t.Fatalf("boundary = %q (%v)", params["boundary"], err)
	}
	mr := multipart.NewReader(m.Body, params["boundary"])
	var parts []string
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p)
		parts = append(parts, strings.ReplaceAll(string(b), "\r\n", "\n"))
	}
	if len(parts) != 2 || parts[1] != msg.HTML {
		t.Fatalf("parts = %q", parts)
	}
}

// The email channel sends the multipart message over SMTP (fake server).
func TestEmailSendsReportAsMultipart(t *testing.T) {
	ch := mustChannel(t, "email")
	host, port, got := fakeSMTP(t)
	cfg := json.RawMessage(fmt.Sprintf(`{"host":%q,"port":%d,"from":"ovp@example.com","to":["ops@example.com"],"tls":"none"}`, host, port))
	msg := reportMessage()
	if err := ch.Send(context.Background(), cfg, msg); err != nil {
		t.Fatal(err)
	}
	c := recv(t, got)
	m, err := mail.ReadMessage(strings.NewReader(c.Data))
	if err != nil {
		t.Fatal(err)
	}
	mediaType, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" {
		t.Fatalf("content type = %q (%v)", m.Header.Get("Content-Type"), err)
	}
	mr := multipart.NewReader(m.Body, params["boundary"])
	for _, want := range []string{"text/plain; charset=utf-8", "text/html; charset=utf-8"} {
		p, err := mr.NextPart()
		if err != nil || p.Header.Get("Content-Type") != want {
			t.Fatalf("part: %v %v", p, err)
		}
	}
}

func TestReportBypassesMinSeverity(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "critical")
	e.addChannel("c", false, "info") // disabled: never receives anything

	e.d.Send(nil, Message{Event: EventReport, Severity: "info", Title: "Weekly report", HTML: "<p>x</p>"})
	seen := map[string]Message{}
	for i := 0; i < 2; i++ {
		call := recv(t, e.fake.calls)
		seen[call.Name] = call.Msg
	}
	for _, name := range []string{"a", "b"} {
		if m, ok := seen[name]; !ok || m.Event != EventReport || m.HTML != "<p>x</p>" {
			t.Fatalf("channel %s: %+v (present=%v)", name, m, ok)
		}
	}

	// An info alert still respects min_severity: b gets only the report sent after it.
	e.d.Send([]int64{a, b}, Message{Event: EventFired, Severity: "info", Title: "disk"})
	e.d.Send([]int64{b}, Message{Event: EventReport, Severity: "info", Title: "Monthly report"})
	for i := 0; i < 2; i++ {
		call := recv(t, e.fake.calls)
		if call.Name == "b" && call.Msg.Event != EventReport {
			t.Fatalf("channel b (min critical) received an info alert: %+v", call.Msg)
		}
	}
}

// C5: a report goes only to the channels it names. When they all fail, the
// failure is audited but the report is not resent to other channels.
func TestReportHasNoFallback(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "info")
	e.setFail("a", -1)

	e.d.Send([]int64{a}, Message{Event: EventReport, Severity: "info", Title: "Weekly report"})
	recv(t, e.fake.calls)
	for _, wait := range []time.Duration{2 * time.Second, 8 * time.Second, 30 * time.Second} {
		if d := recv(t, e.clk.afters); d != wait {
			t.Fatalf("backoff = %v, want %v", d, wait)
		}
		e.clk.Advance(wait)
		recv(t, e.fake.calls)
	}
	// Once a's worker has handled the next job, the failed delivery is
	// finished; a fallback to b would then be queued ahead of b's sync.
	e.setFail("a", 0)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "sync a"})
	if call := recv(t, e.fake.calls); call.Name != "a" || call.Msg.Title != "sync a" {
		t.Fatalf("unexpected call: %+v", call)
	}
	e.d.Send([]int64{b}, Message{Event: EventFired, Severity: "warning", Title: "sync b"})
	if call := recv(t, e.fake.calls); call.Name != "b" || call.Msg.Title != "sync b" {
		t.Fatalf("the report fell back to another channel: %+v", call)
	}
	if n := e.auditCount("notify.failed"); n != 1 {
		t.Fatalf("notify.failed audited %d times, want 1", n)
	}
	var detail string
	if err := e.st.Reader().QueryRow(`SELECT detail FROM audit_log WHERE action='notify.failed'`).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail, `"fallback_channels":[]`) || !strings.Contains(detail, `"event":"report"`) {
		t.Fatalf("audit detail = %s", detail)
	}
}

// C5: a report over the per-minute budget is not folded into "N more
// alerts" (it would be lost); it waits for the next window.
func TestRateLimitHoldsReports(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	suppressed := make(chan struct{}, 100)
	e.d.afterSuppress = func() { suppressed <- struct{}{} }

	for i := 1; i <= ratePerMinute; i++ {
		e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: fmt.Sprintf("alert %d", i)})
	}
	for i := 1; i <= ratePerMinute; i++ {
		recv(t, e.fake.calls)
	}
	e.d.Send([]int64{a}, Message{Event: EventReport, Severity: "info", Title: "Weekly report", HTML: "<p>r</p>"})
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "late alert"})
	recv(t, suppressed)
	recv(t, suppressed)
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("window timer = %v, want 1m", d)
	}
	if len(e.fake.calls) != 0 {
		t.Fatal("a message was sent over the budget")
	}

	e.clk.Advance(time.Minute)
	digest := recv(t, e.fake.calls)
	if digest.Msg.Title != "1 more alerts" || digest.Msg.Severity != "critical" {
		t.Fatalf("digest = %+v (the report must not be counted in it)", digest.Msg)
	}
	report := recv(t, e.fake.calls)
	if report.Msg.Event != EventReport || report.Msg.Title != "Weekly report" || report.Msg.HTML != "<p>r</p>" {
		t.Fatalf("held report = %+v", report.Msg)
	}
	e.d.Close()
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("notify.failed audited %d times", n)
	}
}

// More reports than one window can take go out over the following windows;
// beyond maxHeldReports they fail (audited, no fallback) instead of piling up.
func TestRateLimitHeldReportsSpanWindowsAndAreBounded(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	e.addChannel("b", true, "info")
	suppressed := make(chan struct{}, 200)
	e.d.afterSuppress = func() { suppressed <- struct{}{} }

	for i := 0; i < ratePerMinute; i++ {
		e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "fill"})
		recv(t, e.fake.calls)
	}
	total := maxHeldReports + 1
	for i := 1; i <= total; i++ {
		e.d.Send([]int64{a}, Message{Event: EventReport, Severity: "info", Title: fmt.Sprintf("report %d", i)})
	}
	for i := 0; i < total; i++ {
		recv(t, suppressed)
	}
	recv(t, e.clk.afters)

	next := 1
	for next <= maxHeldReports {
		e.clk.Advance(time.Minute)
		for i := 0; i < ratePerMinute && next <= maxHeldReports; i++ {
			call := recv(t, e.fake.calls)
			if call.Name != "a" || call.Msg.Title != fmt.Sprintf("report %d", next) {
				t.Fatalf("call = %+v, want report %d on a", call, next)
			}
			next++
		}
		if next <= maxHeldReports {
			if d := recv(t, e.clk.afters); d != time.Minute {
				t.Fatalf("next window timer = %v", d)
			}
		}
	}
	e.d.Close()
	if len(e.fake.calls) != 0 {
		t.Fatalf("unexpected extra calls: %d", len(e.fake.calls))
	}
	if n := e.auditCount("notify.failed"); n != 1 {
		t.Fatalf("notify.failed audited %d times, want 1 (the report over the bound)", n)
	}
}

// P5-f: the app (push) channel skips reports. The dispatcher does not target
// it, not even when the report names it, and the channel itself sends nothing.
func TestReportSkipsAppChannel(t *testing.T) {
	e := newDispEnv(t)
	e.d.Use(NewAppChannel(e.st, ""))
	enc, err := e.d.SealConfig(json.RawMessage(`{"user_ids":[],"relay":"https://relay.invalid"}`))
	if err != nil {
		t.Fatal(err)
	}
	app, err := e.st.CreateChannel(context.Background(), &store.Channel{Name: "phones", Type: AppType, ConfigEnc: enc, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	e.addChannel("b", true, "info")

	e.d.Send(nil, Message{Event: EventReport, Severity: "info", Title: "Weekly report"})
	if call := recv(t, e.fake.calls); call.Name != "b" || call.Msg.Event != EventReport {
		t.Fatalf("call = %+v", call)
	}
	e.d.Send([]int64{app}, Message{Event: EventReport, Severity: "info", Title: "Only phones"})
	e.d.Close()
	if e.hasWorker(app) {
		t.Fatal("the app channel was targeted by a report")
	}
	if len(e.fake.calls) != 0 {
		t.Fatalf("a report naming only the app channel went elsewhere: %+v", <-e.fake.calls)
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("notify.failed audited %d times", n)
	}
}

func TestAppChannelSendSkipsReports(t *testing.T) {
	f := newAppFixture(t)
	f.phone(f.user("root", "admin", ""), "fcm", "A", "", "info", "full")
	if err := f.ch.Send(f.ctx, f.config(), reportMessage()); err != nil {
		t.Fatal(err)
	}
	if batches, _ := f.take(); len(batches) != 0 {
		t.Fatalf("a report was pushed: %v", batches)
	}
	// Without any phone a report is still not an error (nothing to fail over).
	g := newAppFixture(t)
	if err := g.ch.Send(g.ctx, g.config(), reportMessage()); err != nil {
		t.Fatalf("report to an app channel without phones: %v", err)
	}
}

// Every chat and push channel sends the plain-text summary of a report:
// the title without an event tag, the summary lines and the panel link,
// never the HTML.
func TestChatChannelsSendReportsAsText(t *testing.T) {
	msg := Message{
		Event: EventReport, Severity: "info", Title: "Weekly-report-ops",
		Body: "Devices-3\nAlerts-5", URL: "https://ovp.example.com/settings/reports/1/history?period=1803254400000",
		HTML: `<p id="html-only-marker">rich</p>`,
		At:   time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC),
	}
	cases := []struct {
		typ  string
		conf func(base string) json.RawMessage
	}{
		{"feishu", func(b string) json.RawMessage { return cfg(t, map[string]string{"webhook": b + "/hook/abc"}) }},
		{"wecom", func(b string) json.RawMessage { return cfg(t, map[string]string{"webhook": b + "/send?key=K"}) }},
		{"dingtalk", func(b string) json.RawMessage {
			return cfg(t, map[string]string{"webhook": b + "/robot/send?access_token=T"})
		}},
		{"bark", func(b string) json.RawMessage { return cfg(t, map[string]string{"server": b + "/", "key": "K"}) }},
		{"webhook", func(b string) json.RawMessage { return cfg(t, map[string]string{"url": b + "/hook"}) }},
		{"telegram", func(b string) json.RawMessage {
			return cfg(t, map[string]string{"bot_token": "1:A", "chat_id": "-1", "api_base": b})
		}},
		{"discord", func(b string) json.RawMessage { return cfg(t, map[string]string{"webhook": b + "/api/webhooks/1/tok"}) }},
		{"slack", func(b string) json.RawMessage { return cfg(t, map[string]string{"webhook": b + "/services/T/B/hook"}) }},
		{"ntfy", func(b string) json.RawMessage { return cfg(t, map[string]string{"server": b, "topic": "ovp"}) }},
		{"gotify", func(b string) json.RawMessage { return cfg(t, map[string]string{"server": b, "token": "x"}) }},
		{"serverchan", func(b string) json.RawMessage {
			useServerchanTurbo(t, b)
			return cfg(t, map[string]string{"sendkey": "SCT1"})
		}},
		{"pushplus", func(b string) json.RawMessage {
			old := pushplusEndpoint
			pushplusEndpoint = b + "/send"
			t.Cleanup(func() { pushplusEndpoint = old })
			return cfg(t, map[string]string{"token": "tok"})
		}},
	}
	replies := map[string]string{
		"feishu": `{"code":0}`, "wecom": `{"errcode":0}`, "dingtalk": `{"errcode":0}`, "bark": `{"code":200}`,
		"telegram": `{"ok":true}`, "serverchan": `{"code":0}`, "pushplus": `{"code":200}`, "gotify": `{"id":1}`,
	}
	for _, tc := range cases {
		t.Run(tc.typ, func(t *testing.T) {
			reply, ok := replies[tc.typ]
			if !ok {
				reply = `{}`
			}
			srv, c := vendorServer(t, 200, reply)
			ch := mustChannel(t, tc.typ)
			if err := ch.Send(context.Background(), tc.conf(srv.URL), msg); err != nil {
				t.Fatalf("send: %v", err)
			}
			body := string(c.Body)
			if strings.Contains(body, "html-only-marker") || strings.Contains(body, "<p") || strings.Contains(body, `\u003cp`) {
				t.Fatalf("the HTML reached a chat channel: %s", body)
			}
			for _, want := range []string{"Weekly-report-ops", "Devices-3", "Alerts-5", "1803254400000"} {
				if !strings.Contains(body, want) {
					t.Errorf("body lacks %q: %s", want, body)
				}
			}
			for _, tag := range []string{"[REPORT]", "[INFO]", `\[REPORT\]`, "%5BREPORT%5D", "%5BINFO%5D"} {
				if strings.Contains(body, tag) {
					t.Errorf("the title carries an event tag %q: %s", tag, body)
				}
			}
		})
	}
	// Every registered channel type is covered here, by TestEmailSendsReportAsMultipart
	// (email) or by TestAppChannelSendSkipsReports (app, added per dispatcher).
	covered := map[string]bool{"email": true, "fake": true}
	for _, tc := range cases {
		covered[tc.typ] = true
	}
	for _, typ := range Types() {
		if !covered[typ] && !strings.HasPrefix(typ, "zz-") {
			t.Errorf("channel type %q has no report test", typ)
		}
	}
}

// ntfy shows a chart, not the alert warning sign, for a report.
func TestNtfyReportTag(t *testing.T) {
	srv, c := vendorServer(t, 200, `{}`)
	msg := reportMessage()
	if err := mustChannel(t, "ntfy").Send(context.Background(), cfg(t, map[string]string{"server": srv.URL, "topic": "ovp"}), msg); err != nil {
		t.Fatal(err)
	}
	var got ntfyBody
	if err := json.Unmarshal(c.Body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Title != msg.Title || got.Priority != 3 || len(got.Tags) != 1 || got.Tags[0] != "bar_chart" || got.Click != msg.URL {
		t.Fatalf("ntfy report body = %+v", got)
	}
}

func TestVendorTitleForReports(t *testing.T) {
	if got := vendorEventTag(EventReport); got != "" {
		t.Fatalf("vendorEventTag(report) = %q, want no tag", got)
	}
	if got := vendorTitle(Message{Event: EventReport, Title: "Weekly report\nops"}); got != "Weekly report ops" {
		t.Fatalf("vendorTitle(report) = %q", got)
	}
}
