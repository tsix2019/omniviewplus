package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var sampleMsg = Message{
	Event: EventFired, Severity: "critical", Title: "Device offline: web-1",
	Body: "No report for 95s (threshold 90s)", Device: "web-1",
	URL: "https://mon.example.com/devices/12", At: time.Unix(1800000000, 0),
}

// sampleTextJSON is sampleMsg.Text() as it appears inside a JSON string.
const sampleTextJSON = `[CRITICAL] Device offline: web-1\nNo report for 95s (threshold 90s)\nDevice: web-1\nTime: 2027-01-15 08:00:00 UTC\nhttps://mon.example.com/devices/12`

func TestMessageFormatting(t *testing.T) {
	if got := sampleMsg.Subject(); got != "[CRITICAL] Device offline: web-1" {
		t.Errorf("subject = %q", got)
	}
	if got, want := sampleMsg.Details(), "No report for 95s (threshold 90s)\nDevice: web-1\nTime: 2027-01-15 08:00:00 UTC"; got != want {
		t.Errorf("details = %q", got)
	}
	if got, want := sampleMsg.Text(), strings.ReplaceAll(sampleTextJSON, `\n`, "\n"); got != want {
		t.Errorf("text = %q", got)
	}
	subjects := map[string]string{
		EventResolved: "[RESOLVED] t", EventRepeat: "[WARNING, repeat] t", EventTest: "[TEST] t", EventSecurity: "[SECURITY] t",
	}
	for ev, want := range subjects {
		if got := (Message{Event: ev, Severity: "warning", Title: "t"}).Subject(); got != want {
			t.Errorf("%s subject = %q, want %q", ev, got, want)
		}
	}
	bare := Message{Event: EventTest, Title: "t", At: time.Unix(1800000000, 0)}
	if got := bare.Text(); got != "[TEST] t\nTime: 2027-01-15 08:00:00 UTC" {
		t.Errorf("bare text = %q", got)
	}
}

func TestTruncateBytes(t *testing.T) {
	if got := truncateBytes("hello", 10); got != "hello" {
		t.Errorf("short string changed: %q", got)
	}
	long := strings.Repeat("告警", 100) // 600 bytes
	got := truncateBytes(long, 50)
	if len(got) > 50 || !strings.HasSuffix(got, "...") || !utf8.ValidString(got) {
		t.Errorf("bad truncation: len=%d %q", len(got), got)
	}
}

// Every cut position through CJK (3-byte) and emoji (4-byte) text must stay valid UTF-8.
func TestTruncateBytesNeverSplitsRunes(t *testing.T) {
	for _, s := range []string{strings.Repeat("告警", 40), strings.Repeat("a告😀", 30)} {
		for max := 3; max < len(s); max++ {
			got := truncateBytes(s, max)
			if len(got) > max || !utf8.ValidString(got) || !strings.HasSuffix(got, "...") {
				t.Fatalf("max=%d: len=%d valid=%v %q", max, len(got), utf8.ValidString(got), got)
			}
			if !strings.HasPrefix(s, strings.TrimSuffix(got, "...")) {
				t.Fatalf("max=%d: result is not a prefix of the input: %q", max, got)
			}
		}
	}
}

func TestSeverity(t *testing.T) {
	cases := []struct {
		sev, min string
		want     bool
	}{
		{"info", "info", true}, {"info", "warning", false}, {"warning", "warning", true},
		{"critical", "warning", true}, {"warning", "critical", false}, {"", "info", true}, {"critical", "", true},
	}
	for _, c := range cases {
		if got := SeverityAtLeast(c.sev, c.min); got != c.want {
			t.Errorf("SeverityAtLeast(%q,%q) = %v", c.sev, c.min, got)
		}
	}
	if !ValidSeverity("critical") || ValidSeverity("fatal") || ValidSeverity("") {
		t.Error("ValidSeverity wrong")
	}
}

type stubChannel struct{ typ string }

func (s stubChannel) Type() string { return s.typ }

func (s stubChannel) Validate(json.RawMessage) error { return nil }

func (s stubChannel) Send(context.Context, json.RawMessage, Message) error { return nil }

func TestRegistry(t *testing.T) {
	Register(stubChannel{"zz-stub"})
	c, ok := Get("zz-stub")
	if !ok || c.Type() != "zz-stub" {
		t.Fatal("registered channel not found")
	}
	if _, ok := Get("nope"); ok {
		t.Fatal("unknown type found")
	}
	types := Types()
	if types[len(types)-1] != "zz-stub" {
		t.Fatalf("Types() not sorted or missing stub: %v", types)
	}
}

func TestDecodeConfigAndURL(t *testing.T) {
	var c struct {
		A string `json:"a"`
	}
	if err := decodeConfig(json.RawMessage(`{"a":"x"}`), &c); err != nil || c.A != "x" {
		t.Fatalf("decode: %v %+v", err, c)
	}
	if err := decodeConfig(json.RawMessage(`{"a":"x","b":1}`), &c); err == nil {
		t.Fatal("unknown field accepted")
	}
	for _, bad := range []string{"", "ftp://x/y", "https://", "not a url", "/relative"} {
		if err := validateHTTPURL("webhook", bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := validateHTTPURL("webhook", "https://open.feishu.cn/open-apis/bot/v2/hook/x"); err != nil {
		t.Errorf("rejected good url: %v", err)
	}
}

func TestPostJSONAndRedaction(t *testing.T) {
	srv, got := captureServer(t, 200, `{"errcode":0,"errmsg":"ok"}`)
	status, body, err := postJSON(context.Background(), srv.URL+"/x?key=SECRET", http.Header{"X-Test": {"1"}}, map[string]string{"a": "<b>&"})
	if err != nil || status != 200 {
		t.Fatalf("post: %v %d", err, status)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Body != `{"a":"<b>&"}` || req.Header.Get("Content-Type") != "application/json; charset=utf-8" ||
		req.Header.Get("User-Agent") != "OmniViewPlus" || req.Header.Get("X-Test") != "1" {
		t.Fatalf("unexpected request: %+v", req)
	}
	if err := checkErrcode("wecom", status, body); err != nil {
		t.Fatalf("checkErrcode: %v", err)
	}
	if err := checkErrcode("wecom", 200, []byte(`{"errcode":93000,"errmsg":"invalid webhook url"}`)); err == nil || !strings.Contains(err.Error(), "93000") {
		t.Fatalf("errcode not reported: %v", err)
	}
	if err := checkErrcode("wecom", 502, nil); err == nil {
		t.Fatal("non-200 accepted")
	}

	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	_, _, err = postJSON(context.Background(), deadURL+"/bot123:ABC/send?key=SECRET", nil, map[string]string{})
	if err == nil {
		t.Fatal("expected a connection error")
	}
	if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "123:ABC") {
		t.Fatalf("error leaks the request URL: %v", err)
	}
}

// Secrets live in the query string (WeCom key), in the path (Telegram bot token,
// Feishu hook token) or in both; none may survive into the returned error, and
// the error must not still be a *url.Error that could print the URL.
func TestPostBytesErrorsNeverLeakSecrets(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	cases := []struct {
		name, path string
		ctx        context.Context
		secrets    []string
	}{
		{"query key", "/cgi-bin/webhook/send?key=QUERYSECRET", context.Background(), []string{"QUERYSECRET", "webhook/send"}},
		{"telegram path token", "/bot123456:TGSECRET/sendMessage", context.Background(), []string{"TGSECRET", "123456", "sendMessage"}},
		{"feishu path token", "/open-apis/bot/v2/hook/FEISHUSECRET", context.Background(), []string{"FEISHUSECRET", "open-apis"}},
		{"cancelled context", "/hook/CTXSECRET?key=CTXKEY", cancelled, []string{"CTXSECRET", "CTXKEY"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := postBytes(c.ctx, deadURL+c.path, nil, []byte(`{}`))
			if err == nil {
				t.Fatal("expected an error")
			}
			for _, s := range c.secrets {
				if strings.Contains(err.Error(), s) {
					t.Errorf("error leaks %q: %v", s, err)
				}
			}
			var ue *url.Error
			if errors.As(err, &ue) {
				t.Errorf("error still wraps a *url.Error: %v", err)
			}
			if strings.Contains(err.Error(), deadURL) {
				t.Errorf("error contains the request URL: %v", err)
			}
		})
	}

	// A URL that cannot even be parsed must not be echoed back either.
	_, _, err := postBytes(context.Background(), "http://bad host/hook/PARSESECRET\x7f", nil, nil)
	if err == nil || strings.Contains(err.Error(), "PARSESECRET") {
		t.Errorf("parse error leaks URL or is nil: %v", err)
	}
}
