package notify

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestSlackSend(t *testing.T) {
	srv, c := vendorServer(t, 200, "ok")
	conf := cfg(t, map[string]string{"webhook": srv.URL + "/services/T000/B000/hook-secret"})

	if err := (slackChannel{}).Send(context.Background(), conf, vendorMsg); err != nil {
		t.Fatal(err)
	}
	if c.Method != "POST" || c.Path != "/services/T000/B000/hook-secret" || c.ContentType != "application/json" {
		t.Fatalf("request = %s %s (%s)", c.Method, c.Path, c.ContentType)
	}
	assertJSONBody(t, c.Body, `{"text": "*[FIRING] CPU high*\ncpu.usage = 97.5 (&gt; 90)\nDevice: web-1\nSeverity: critical\nTime: 2027-03-01T08:30:00Z\n<https://mon.example.com/alerts>"}`)
}

func TestSlackEscapesControlCharacters(t *testing.T) {
	srv, c := vendorServer(t, 200, "ok")
	msg := Message{Event: "test", Title: "a <b> & c", Body: "x > y && y < z <!channel>"}
	if err := (slackChannel{}).Send(context.Background(), cfg(t, map[string]string{"webhook": srv.URL + "/w"}), msg); err != nil {
		t.Fatal(err)
	}
	assertJSONBody(t, c.Body, `{"text": "*[TEST] a &lt;b&gt; &amp; c*\nx &gt; y &amp;&amp; y &lt; z &lt;!channel&gt;"}`)
}

func TestSlackErrors(t *testing.T) {
	srv, _ := vendorServer(t, 404, "no_service")
	conf := cfg(t, map[string]string{"webhook": srv.URL + "/services/T000/B000/hook-secret"})
	err := (slackChannel{}).Send(context.Background(), conf, vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "no_service") {
		t.Fatalf("err = %v, want HTTP 404 no_service", err)
	}
	if strings.Contains(err.Error(), "hook-secret") {
		t.Fatalf("error leaks the webhook secret: %v", err)
	}

	// A Slack-compatible host (e.g. Mattermost, lowercase alphanumeric hook
	// ids) may answer with the hook id itself: it is scrubbed like any secret.
	srv, _ = vendorServer(t, 400, "x7kq3hook9secret")
	conf = cfg(t, map[string]string{"webhook": srv.URL + "/hooks/x7kq3hook9secret"})
	err = (slackChannel{}).Send(context.Background(), conf, vendorMsg)
	if err == nil || err.Error() != "slack: http 400: ***" {
		t.Fatalf("err = %v, want %q", err, "slack: http 400: ***")
	}

	// A11-4: only a Slack error identifier is echoed, never another body.
	for _, resp := range []string{"<html>internal admin page</html>", "Invalid token hook-secret", strings.Repeat("a", 65)} {
		srv, _ := vendorServer(t, 400, resp)
		conf := cfg(t, map[string]string{"webhook": srv.URL + "/services/T000/B000/hook-secret"})
		err := (slackChannel{}).Send(context.Background(), conf, vendorMsg)
		if err == nil || err.Error() != "slack: http 400" {
			t.Fatalf("err = %v, want exactly %q", err, "slack: http 400")
		}
	}
}

func TestSlackDoesNotFollowRedirects(t *testing.T) {
	origin, target := vendorRedirector(t)
	conf := cfg(t, map[string]string{"webhook": origin + "/services/T000/B000/hook-secret"})
	err := (slackChannel{}).Send(context.Background(), conf, vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "307") {
		t.Fatalf("err = %v, want HTTP 307", err)
	}
	if target.Hits != 0 {
		t.Fatalf("redirect target received the request: %+v", target)
	}
}

func TestSlackValidate(t *testing.T) {
	ch := slackChannel{}
	if ch.Type() != "slack" {
		t.Fatalf("Type = %q", ch.Type())
	}
	if err := ch.Validate(cfg(t, map[string]string{"webhook": "https://hooks.slack.com/services/T0/B0/x"})); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	for name, raw := range map[string]string{
		"missing webhook":  `{}`,
		"not a url":        `{"webhook": "slack"}`,
		"not json":         `nope`,
		"trailing slash":   `{"webhook": "https://hooks.slack.com/services/T0/B0/x/"}`,
		"unknown field":    `{"webhook": "https://hooks.slack.com/services/T0/B0/x", "channel": "#ops"}`,
		"case variant key": `{"Webhook": "https://hooks.slack.com/services/T0/B0/x"}`,
	} {
		if err := ch.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got, ok := Get("slack"); !ok || got.Type() != "slack" {
		t.Fatal("slack channel is not registered")
	}
}
