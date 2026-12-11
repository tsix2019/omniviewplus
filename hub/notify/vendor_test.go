package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// vendorMsg is the sample alert used by all vendor channel tests.
var vendorMsg = Message{
	Event: "fired", Severity: "critical", Title: "CPU high",
	Body:   "cpu.usage = 97.5 (> 90)",
	Device: "web-1", URL: "https://mon.example.com/alerts",
	At: time.Date(2027, 3, 1, 8, 30, 0, 0, time.UTC),
}

type vendorCapture struct {
	Method, Path, RawQuery, ContentType string
	Header                              http.Header
	Body                                []byte
	Hits                                int
}

// vendorServer starts a fake vendor endpoint that records the last request and
// answers with the given status and body.
func vendorServer(t *testing.T, status int, respBody string) (*httptest.Server, *vendorCapture) {
	t.Helper()
	c := &vendorCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.Hits++
		c.Method, c.Path, c.RawQuery = r.Method, r.URL.Path, r.URL.RawQuery
		c.ContentType = r.Header.Get("Content-Type")
		c.Header = r.Header.Clone()
		c.Body, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		io.WriteString(w, respBody)
	}))
	t.Cleanup(srv.Close)
	return srv, c
}

// vendorRedirector starts a server that answers every request with a 307 to a
// second server, which would accept anything. A 307 makes a client that
// follows redirects replay the method, body and headers (secrets included).
// It returns the redirecting server's URL and the target's capture, whose Hits
// must stay 0.
func vendorRedirector(t *testing.T) (string, *vendorCapture) {
	t.Helper()
	target, c := vendorServer(t, 200, `{"code": 0}`)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(origin.Close)
	return origin.URL, c
}

// assertJSONBody compares two JSON documents by value, so key order and the way
// encoding/json escapes "<", ">" and "&" as \u00XX sequences do not matter.
func assertJSONBody(t *testing.T, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("request body is not JSON: %v\n%s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("bad expectation: %v", err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatalf("request body\n got: %s\nwant: %s", got, want)
	}
}

func cfg(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVendorEventTagAndTitle(t *testing.T) {
	cases := map[string]string{
		"fired": "FIRING", "resolved": "RESOLVED", "repeat": "STILL FIRING",
		"escalated": "ESCALATED", "test": "TEST", "security": "SECURITY", "custom": "CUSTOM",
	}
	for event, want := range cases {
		if got := vendorEventTag(event); got != want {
			t.Errorf("vendorEventTag(%q) = %q, want %q", event, got, want)
		}
	}
	if got := vendorTitle(vendorMsg); got != "[FIRING] CPU high" {
		t.Errorf("vendorTitle = %q", got)
	}
	// D2: the title is one line without control or bidi characters.
	if got := vendorTitle(Message{Event: "test", Title: "a\nb\u202ec\x07d"}); got != "[TEST] a bcd" {
		t.Errorf("vendorTitle cleaning = %q", got)
	}
}

func TestVendorLines(t *testing.T) {
	want := []string{
		"cpu.usage = 97.5 (> 90)", "Device: web-1", "Severity: critical",
		"Time: 2027-03-01T08:30:00Z", "https://mon.example.com/alerts",
	}
	if got := vendorLines(vendorMsg, true, true); !reflect.DeepEqual(got, want) {
		t.Errorf("all lines = %q", got)
	}
	if got := vendorLines(vendorMsg, false, false); !reflect.DeepEqual(got, want[:3]) {
		t.Errorf("without time and url = %q", got)
	}
	multi := Message{Body: "line 1\nline 2"}
	if got := vendorLines(multi, true, true); !reflect.DeepEqual(got, []string{"line 1", "line 2"}) {
		t.Errorf("empty fields are skipped, body is split: %q", got)
	}
	// D2: control and bidi characters are removed from every line.
	dirty := Message{Body: "a\u202eb\r\nc\x00d", Device: "web\u2066-1", Severity: "crit\tical"}
	if got := vendorLines(dirty, false, false); !reflect.DeepEqual(got, []string{"ab", "cd", "Device: web-1", "Severity: critical"}) {
		t.Errorf("cleaned lines = %q", got)
	}
}

func TestVendorTrunc(t *testing.T) {
	if got := vendorTrunc("héllo", 5); got != "héllo" {
		t.Errorf("no truncation needed: %q", got)
	}
	if got := vendorTrunc("héllo wörld", 6); got != "héllo…" {
		t.Errorf("truncated = %q, want %q", got, "héllo…")
	}
}

func TestVendorMarkdownEscape(t *testing.T) {
	in := "a\\b *c* _d_ ~e~ `f` |g| [h](http://x) <i> # j"
	want := "a\\\\b \\*c\\* \\_d\\_ \\~e\\~ \\`f\\` \\|g\\| \\[h\\](http://x) \\<i\\> \\# j"
	if got := vendorMarkdown(in); got != want {
		t.Errorf("vendorMarkdown = %q, want %q", got, want)
	}
}

func TestVendorErrMsg(t *testing.T) {
	endpoint := "https://h.example/api/webhooks/42/tok-secret?x=qsecret"
	got := vendorErrMsg("bad\nwebhook /api/webhooks/42/tok-secret \u202eand tok-secret, qsecret, key-1",
		endpoint, append(vendorWebhookTokens(endpoint), "key-1", "")...)
	for _, leak := range []string{"tok-secret", "qsecret", "key-1", "\n", "\u202e"} {
		if strings.Contains(got, leak) {
			t.Errorf("vendorErrMsg = %q contains %q", got, leak)
		}
	}
	if !strings.HasPrefix(got, "bad webhook ***") {
		t.Errorf("vendorErrMsg = %q", got)
	}
	// A secret split by a control character is reassembled by the cleaning
	// and then scrubbed.
	if got := vendorErrMsg("k\x00ey-1", "", "key-1"); strings.Contains(got, "key-1") {
		t.Errorf("split secret survived: %q", got)
	}
	// Longest first: an endpoint part that is a prefix of a secret must not
	// leave the rest of the secret behind.
	if got := vendorErrMsg("bad token abcXYZ", "https://h.example/hook?k=abc", "abcXYZ"); got != "bad token ***" {
		t.Errorf("prefix overlap = %q, want %q", got, "bad token ***")
	}
	// Only the parts named secret are scrubbed: a path word in an endpoint
	// built from a public base is not.
	if got := vendorErrMsg("field message is required", "https://g.example.com", "tok"); got != "field message is required" {
		t.Errorf("non-secret text scrubbed: %q", got)
	}
	if got := vendorWebhookTokens("https://discord.com/api/webhooks/1/tok?wait=true"); !reflect.DeepEqual(got, []string{"tok", "tok"}) {
		t.Errorf("vendorWebhookTokens = %q", got)
	}
	// A token with escapes is scrubbed in both its escaped and decoded form.
	escaped := "https://h.example/api/webhooks/42/tok%2Dsecret"
	if got := vendorErrMsg("bad tok%2Dsecret, tok-secret", escaped, vendorWebhookTokens(escaped)...); got != "bad ***, ***" {
		t.Errorf("escaped token = %q, want %q", got, "bad ***, ***")
	}
	// The userinfo is scrubbed as a whole and as its decoded user name and
	// password.
	withUser := "https://alice-ops:pw%21secret@h.example/x"
	if got := vendorErrMsg("user alice-ops, password pw!secret, raw pw%21secret", withUser); got != "user ***, password ***, raw ***" {
		t.Errorf("userinfo = %q, want %q", got, "user ***, password ***, raw ***")
	}
	if got := vendorErrMsg(strings.Repeat("x", 500), ""); len(got) > 200 {
		t.Errorf("message has %d bytes, want at most 200", len(got))
	}
}

func TestVendorCheckURL(t *testing.T) {
	for _, ok := range []string{"https://discord.com/api/webhooks/1/x", "http://127.0.0.1:8080/hook"} {
		if err := vendorCheckURL("webhook", ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "discord.com/hook", "ftp://example.com/x", "https://", "://x", "http://:8080/x"} {
		if err := vendorCheckURL("webhook", bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestVendorCheckWebhook(t *testing.T) {
	for _, ok := range []string{"https://discord.com/api/webhooks/1/x", "https://hooks.slack.com/services/T0/B0/x?a=1"} {
		if err := vendorCheckWebhook("webhook", ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	// D16: masking hides the last path segment; a webhook without one would be
	// shown in clear.
	for _, bad := range []string{
		"", "http://:8080/x", "https://discord.com", "https://discord.com/",
		"https://discord.com/api/webhooks/1/tok/", "https://discord.com/api/webhooks/1/tok/?wait=true",
		"https://discord.com/api/webhooks/1/tok/#f",
		// Discord's Slack- and GitHub-compatible forms end in a fixed word,
		// which masking would hide instead of the token.
		"https://discord.com/api/webhooks/1/tok/slack", "https://discord.com/api/webhooks/1/tok/github",
		"https://discord.com/api/webhooks/1/tok/Slack", "https://discord.com/api/webhooks/1/tok/GITHUB?wait=true",
		// The vendor routes on the decoded path, so an escaped fixed word is
		// the same form, and an escaped trailing "/" is a trailing "/".
		"https://discord.com/api/webhooks/1/tok/sl%61ck", "https://discord.com/api/webhooks/1/tok/%67ithub",
		"https://discord.com/api/webhooks/1/tok%2Fslack", "https://discord.com/api/webhooks/1/tok%2F",
		// Dot segments are resolved away by the vendor, leaving the token
		// before them in clear.
		"https://discord.com/api/webhooks/1/tok/.", "https://discord.com/api/webhooks/1/tok/..",
		"https://hooks.slack.com/services/T0/B0/x/%2e", "https://hooks.slack.com/services/T0/B0/x/%2E%2e?a=1",
		"https://discord.com/api/webhooks/1/tok%2F..",
	} {
		if err := vendorCheckWebhook("webhook", bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestVendorConfigIsStrict(t *testing.T) {
	var c struct {
		SendKey string `json:"sendkey"`
	}
	// A11-2: case variants would slip past the exact-key masking.
	for _, raw := range []string{`{"SENDKEY": "x"}`, `{"sendkey": "x", "extra": 1}`, `{"sendkey": "a", "sendkey": "b"}`, `nope`, `null`} {
		if err := vendorConfig(json.RawMessage(raw), &c); err == nil {
			t.Errorf("%s accepted", raw)
		}
	}
	if err := vendorConfig(json.RawMessage(`{"sendkey": "x"}`), &c); err != nil || c.SendKey != "x" {
		t.Fatalf("valid config: %v %+v", err, c)
	}
}

func TestVendorPost(t *testing.T) {
	srv, c := vendorServer(t, 201, "created")
	status, body, err := vendorPost(context.Background(), srv.URL+"/hook/secret-token?x=1", "text/plain",
		map[string]string{"X-Test": "1"}, []byte("payload"))
	if err != nil || status != 201 || string(body) != "created" {
		t.Fatalf("vendorPost = (%d, %q, %v)", status, body, err)
	}
	if c.Method != "POST" || c.Path != "/hook/secret-token" || c.RawQuery != "x=1" || c.ContentType != "text/plain" ||
		c.Header.Get("X-Test") != "1" || c.Header.Get("User-Agent") != "OmniViewPlus" || string(c.Body) != "payload" {
		t.Fatalf("captured request = %+v", c)
	}

	// Transport errors must not leak the URL (it contains the webhook secret).
	srv.Close()
	_, _, err = vendorPost(context.Background(), srv.URL+"/hook/secret-token", "text/plain", nil, nil)
	if err == nil {
		t.Fatal("no error from a closed server")
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("error leaks the URL: %v", err)
	}
}

// A11-1: redirects are never followed, so headers and bodies carrying secrets
// are never replayed to another host.
func TestVendorPostDoesNotFollowRedirects(t *testing.T) {
	origin, target := vendorRedirector(t)
	status, _, err := vendorPost(context.Background(), origin+"/hook", "application/json",
		map[string]string{"X-Gotify-Key": "key-secret"}, []byte(`{"token":"tok-secret"}`))
	if err != nil || status != http.StatusTemporaryRedirect {
		t.Fatalf("vendorPost = (%d, %v), want the 307 itself", status, err)
	}
	if target.Hits != 0 {
		t.Fatalf("redirect target received %d request(s): %+v", target.Hits, target)
	}
}

func TestPhase2ChannelsRegistered(t *testing.T) {
	for _, typ := range []string{"discord", "slack", "gotify", "serverchan", "pushplus"} {
		ch, ok := Get(typ)
		if !ok || ch.Type() != typ {
			t.Errorf("channel %q is not registered", typ)
		}
	}
}
