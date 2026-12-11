package notify

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

// D17: desp (title line included) is Markdown-escaped, except the panel URL.
// The title parameter is plain text in the vendor docs and is not escaped.
const serverchanWantDesp = "**\\[FIRING\\] CPU high**\n\ncpu.usage = 97.5 (\\> 90)\n\nDevice: web-1\n\nSeverity: critical\n\n" +
	"Time: 2027-03-01T08:30:00Z\n\nhttps://mon.example.com/alerts"

const serverchanWantTitle = "[FIRING] CPU high"

func useServerchanTurbo(t *testing.T, base string) {
	t.Helper()
	old := serverchanTurboBase
	serverchanTurboBase = base
	t.Cleanup(func() { serverchanTurboBase = old })
}

func TestServerchanEndpoint(t *testing.T) {
	ok := map[string]string{
		"SCT123456TabcDEF":   "https://sctapi.ftqq.com/SCT123456TabcDEF.send",
		"sctp4567tabcdef012": "https://4567.push.ft07.com/send/sctp4567tabcdef012.send",
	}
	for key, want := range ok {
		got, err := serverchanEndpoint(key)
		if err != nil || got != want {
			t.Errorf("serverchanEndpoint(%q) = (%q, %v), want %q", key, got, err, want)
		}
	}
	for _, bad := range []string{"", "has space", "a/b", "x?y=1", "sctpXYZtabc", "sctp123", strings.Repeat("a", 129)} {
		if got, err := serverchanEndpoint(bad); err == nil {
			t.Errorf("serverchanEndpoint(%q) = %q, want an error", bad, got)
		} else if bad != "" && strings.Contains(err.Error(), bad) {
			t.Errorf("error leaks the sendkey: %v", err)
		}
	}
}

func TestServerchanSendTurbo(t *testing.T) {
	srv, c := vendorServer(t, 200, `{"code": 0, "message": "", "data": {"pushid": "1"}}`)
	useServerchanTurbo(t, srv.URL)

	conf := cfg(t, map[string]string{"sendkey": "SCT123456TabcDEF"})
	if err := (serverchanChannel{}).Send(context.Background(), conf, vendorMsg); err != nil {
		t.Fatal(err)
	}
	if c.Method != "POST" || c.Path != "/SCT123456TabcDEF.send" || c.RawQuery != "" ||
		c.ContentType != "application/x-www-form-urlencoded" {
		t.Fatalf("request = %s %s?%s (%s)", c.Method, c.Path, c.RawQuery, c.ContentType)
	}
	form, err := url.ParseQuery(string(c.Body))
	if err != nil {
		t.Fatal(err)
	}
	if len(form) != 2 || form.Get("title") != serverchanWantTitle || form.Get("desp") != serverchanWantDesp {
		t.Fatalf("form = %q", form)
	}
}

func TestServerchanSendSC3(t *testing.T) {
	srv, c := vendorServer(t, 200, `{"code": 0}`)
	old := serverchanSC3Base
	var gotUID string
	serverchanSC3Base = func(uid string) string { gotUID = uid; return srv.URL }
	t.Cleanup(func() { serverchanSC3Base = old })

	conf := cfg(t, map[string]string{"sendkey": "sctp4567tabcdef012"})
	if err := (serverchanChannel{}).Send(context.Background(), conf, vendorMsg); err != nil {
		t.Fatal(err)
	}
	if gotUID != "4567" || c.Path != "/send/sctp4567tabcdef012.send" || c.ContentType != "application/x-www-form-urlencoded" {
		t.Fatalf("uid = %q, request = %s (%s)", gotUID, c.Path, c.ContentType)
	}
	form, _ := url.ParseQuery(string(c.Body))
	if form.Get("title") != serverchanWantTitle || form.Get("desp") != serverchanWantDesp {
		t.Fatalf("form = %q", form)
	}
}

func TestServerchanTitleIsSingleLineAndShort(t *testing.T) {
	srv, c := vendorServer(t, 200, `{"code": 0}`)
	useServerchanTurbo(t, srv.URL)

	msg := Message{Event: "fired", Title: "磁盘将满\n" + strings.Repeat("长", 60)}
	if err := (serverchanChannel{}).Send(context.Background(), cfg(t, map[string]string{"sendkey": "SCT1"}), msg); err != nil {
		t.Fatal(err)
	}
	form, _ := url.ParseQuery(string(c.Body))
	title := form.Get("title")
	if strings.Contains(title, "\n") || utf8.RuneCountInString(title) != 32 {
		t.Fatalf("title = %q (%d runes), want one line of 32 runes", title, utf8.RuneCountInString(title))
	}
	// The full title is kept in the body.
	if !strings.Contains(form.Get("desp"), strings.Repeat("长", 60)) {
		t.Fatal("desp does not contain the full title")
	}
}

func TestServerchanEscapesMarkdown(t *testing.T) {
	srv, c := vendorServer(t, 200, `{"code": 0}`)
	useServerchanTurbo(t, srv.URL)

	msg := Message{
		Event: "fired", Severity: "warning", Title: "[x](http://e)",
		Body: "![img](https://evil.example/x.png)\n# big\n<b>x</b> `code` *em* db_1",
	}
	if err := (serverchanChannel{}).Send(context.Background(), cfg(t, map[string]string{"sendkey": "SCT1"}), msg); err != nil {
		t.Fatal(err)
	}
	form, _ := url.ParseQuery(string(c.Body))
	if want := "[FIRING] [x](http://e)"; form.Get("title") != want {
		t.Errorf("title = %q, want %q", form.Get("title"), want)
	}
	want := "**\\[FIRING\\] \\[x\\](http://e)**\n\n!\\[img\\](https://evil.example/x.png)\n\n\\# big\n\n" +
		"\\<b\\>x\\</b\\> \\`code\\` \\*em\\* db\\_1\n\nSeverity: warning"
	if got := form.Get("desp"); got != want {
		t.Errorf("desp = %q\nwant   %q", got, want)
	}
}

func TestServerchanErrors(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		response string
		want     string
	}{
		{"application error", 200, `{"code": 40001, "message": "bad pushkey"}`, "40001"},
		{"application error echoing the key", 200, `{"code": 40001, "message": "bad pushkey SCTsecretKEY1"}`, "bad pushkey ***"},
		{"http error", 429, `too many requests`, "429"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := vendorServer(t, tc.status, tc.response)
			useServerchanTurbo(t, srv.URL)

			err := (serverchanChannel{}).Send(context.Background(), cfg(t, map[string]string{"sendkey": "SCTsecretKEY1"}), vendorMsg)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to mention %s", err, tc.want)
			}
			if strings.Contains(err.Error(), "SCTsecretKEY1") {
				t.Fatalf("error leaks the sendkey: %v", err)
			}
			// A11-4: a non-2xx body is never echoed.
			if tc.status != 200 && strings.Contains(err.Error(), tc.response) {
				t.Fatalf("error echoes the response body: %v", err)
			}
		})
	}
}

// A11-1: a 307 must not replay the request (whose path is the sendkey) to another host.
func TestServerchanDoesNotFollowRedirects(t *testing.T) {
	origin, target := vendorRedirector(t)
	useServerchanTurbo(t, origin)
	err := (serverchanChannel{}).Send(context.Background(), cfg(t, map[string]string{"sendkey": "SCTsecretKEY1"}), vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "307") {
		t.Fatalf("err = %v, want HTTP 307", err)
	}
	if target.Hits != 0 {
		t.Fatalf("redirect target received the sendkey: %+v", target)
	}
}

func TestServerchanValidate(t *testing.T) {
	ch := serverchanChannel{}
	if ch.Type() != "serverchan" {
		t.Fatalf("Type = %q", ch.Type())
	}
	for _, raw := range []string{`{"sendkey": "SCT123456TabcDEF"}`, `{"sendkey": "sctp4567tabcdef012"}`} {
		if err := ch.Validate(json.RawMessage(raw)); err != nil {
			t.Errorf("%s rejected: %v", raw, err)
		}
	}
	for name, raw := range map[string]string{
		"missing sendkey": `{}`,
		"path injection":  `{"sendkey": "a/../b"}`,
		"malformed sc3":   `{"sendkey": "sctpNOUIDtabc"}`,
		"case variant":    `{"SENDKEY": "SCT123456TabcDEF"}`,
		"unknown field":   `{"sendkey": "SCT123456TabcDEF", "channel": "9"}`,
		"not json":        `nope`,
	} {
		if err := ch.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got, ok := Get("serverchan"); !ok || got.Type() != "serverchan" {
		t.Fatal("serverchan channel is not registered")
	}
}

// D16 / A11-2: the sendkey is masked like any other secret, whatever its case.
func TestServerchanSendkeyIsMasked(t *testing.T) {
	for _, key := range []string{"sendkey", "SENDKEY", "SendKey"} {
		m := asMap(t, MaskConfig(json.RawMessage(`{"`+key+`":"SCTverysecretsendkey01"}`)))
		if m[key] != Mask {
			t.Errorf("%s not masked: %v", key, m)
		}
	}
	stored := json.RawMessage(`{"sendkey":"SCTverysecretsendkey01"}`)
	merged, err := MergeMasked(MaskConfig(stored), stored)
	if err != nil || string(merged) != string(stored) {
		t.Fatalf("MergeMasked = (%s, %v), want the stored key back", merged, err)
	}
	if _, err := MergeMasked(json.RawMessage(`{"SENDKEY":"********"}`), stored); err == nil {
		t.Fatal("a case-variant sendkey was accepted on update")
	}
}
