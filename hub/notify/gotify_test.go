package notify

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestGotifySend(t *testing.T) {
	srv, c := vendorServer(t, 200, `{"id": 1}`)
	// A server URL with a sub-path and a trailing slash must still work.
	conf := cfg(t, map[string]any{"server": srv.URL + "/gotify/", "token": "app-token-secret"})

	if err := (gotifyChannel{}).Send(context.Background(), conf, vendorMsg); err != nil {
		t.Fatal(err)
	}
	if c.Method != "POST" || c.Path != "/gotify/message" || c.RawQuery != "" || c.ContentType != "application/json" {
		t.Fatalf("request = %s %s?%s (%s)", c.Method, c.Path, c.RawQuery, c.ContentType)
	}
	if got := c.Header.Get("X-Gotify-Key"); got != "app-token-secret" {
		t.Fatalf("X-Gotify-Key = %q", got)
	}
	assertJSONBody(t, c.Body, `{
		"title": "[FIRING] CPU high",
		"message": "cpu.usage = 97.5 (> 90)\nDevice: web-1\nSeverity: critical\nTime: 2027-03-01T08:30:00Z\nhttps://mon.example.com/alerts",
		"priority": 8
	}`)
}

func TestGotifyEndpoint(t *testing.T) {
	for server, want := range map[string]string{
		"https://g.example.com":          "https://g.example.com/message",
		"https://g.example.com/":         "https://g.example.com/message",
		"https://g.example.com/gotify//": "https://g.example.com/gotify/message",
		"https://g.example.com/a?x=1":    "https://g.example.com/a/message?x=1",
	} {
		if got := gotifyEndpoint(server); got != want {
			t.Errorf("gotifyEndpoint(%q) = %q, want %q", server, got, want)
		}
	}
}

func TestGotifyMessageIsNeverEmpty(t *testing.T) {
	srv, c := vendorServer(t, 200, `{}`)
	msg := Message{Event: "test", Title: "hello"}
	if err := (gotifyChannel{}).Send(context.Background(), cfg(t, map[string]any{"server": srv.URL, "token": "x"}), msg); err != nil {
		t.Fatal(err)
	}
	assertJSONBody(t, c.Body, `{"title": "[TEST] hello", "message": "[TEST] hello", "priority": 2}`)
}

func TestGotifyPriority(t *testing.T) {
	zero, ten := 0, 10
	cases := []struct {
		name            string
		event, severity string
		override        *int
		want            float64
	}{
		{"critical", "fired", "critical", nil, 8},
		{"warning", "fired", "warning", nil, 5},
		{"info", "fired", "info", nil, 2},
		{"escalated keeps the severity mapping", "escalated", "warning", nil, 5},
		{"resolved is quiet", "resolved", "critical", nil, 2},
		{"explicit priority wins", "resolved", "info", &ten, 10},
		{"explicit zero is respected", "fired", "critical", &zero, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, c := vendorServer(t, 200, `{}`)
			conf := map[string]any{"server": srv.URL, "token": "x"}
			if tc.override != nil {
				conf["priority"] = *tc.override
			}
			msg := Message{Event: tc.event, Severity: tc.severity, Title: "t"}
			if err := (gotifyChannel{}).Send(context.Background(), cfg(t, conf), msg); err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(c.Body, &got); err != nil {
				t.Fatal(err)
			}
			if got["priority"] != tc.want {
				t.Fatalf("priority = %v, want %v", got["priority"], tc.want)
			}
		})
	}
}

func TestGotifyErrors(t *testing.T) {
	srv, _ := vendorServer(t, 401, `{"error": "Unauthorized", "errorCode": 401, "errorDescription": "you need to provide a valid access token or user credentials to access this api"}`)
	conf := cfg(t, map[string]any{"server": srv.URL, "token": "app-token-secret"})
	err := (gotifyChannel{}).Send(context.Background(), conf, vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "Unauthorized") {
		t.Fatalf("err = %v, want HTTP 401 Unauthorized", err)
	}
	if strings.Contains(err.Error(), "app-token-secret") {
		t.Fatalf("error leaks the token: %v", err)
	}

	// The endpoint's fixed "message" segment is not a secret and stays readable.
	srv, _ = vendorServer(t, 400, `{"error": "Bad Request", "errorCode": 400, "errorDescription": "Field 'message' is required"}`)
	err = (gotifyChannel{}).Send(context.Background(), cfg(t, map[string]any{"server": srv.URL, "token": "x"}), vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "Field 'message' is required") {
		t.Fatalf("err = %v, want the vendor description intact", err)
	}

	// The server's userinfo and query are secrets too: a description that
	// repeats them is scrubbed, escaped or decoded.
	srv, _ = vendorServer(t, 400, `{"error": "Bad Request", "errorDescription": "user gotify-admin pass pw!secret raw pw%21secret query qv-secret"}`)
	server := "http://gotify-admin:pw%21secret@" + strings.TrimPrefix(srv.URL, "http://") + "/?k=qv-secret"
	err = (gotifyChannel{}).Send(context.Background(), cfg(t, map[string]any{"server": server, "token": "x"}), vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("err = %v, want HTTP 400", err)
	}
	for _, leak := range []string{"gotify-admin", "pw!secret", "pw%21secret", "qv-secret"} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("error leaks %q: %v", leak, err)
		}
	}

	// A11-4: other bodies are never echoed; a message repeating the token is scrubbed.
	for _, resp := range []string{"internal page app-token-secret 10.0.0.5", `{"error": "Bad", "errorDescription": "token app-token-secret"}`} {
		srv, _ := vendorServer(t, 500, resp)
		conf := cfg(t, map[string]any{"server": srv.URL, "token": "app-token-secret"})
		err := (gotifyChannel{}).Send(context.Background(), conf, vendorMsg)
		if err == nil || !strings.Contains(err.Error(), "500") {
			t.Fatalf("err = %v, want HTTP 500", err)
		}
		if strings.Contains(err.Error(), "app-token-secret") || strings.Contains(err.Error(), "10.0.0.5") {
			t.Fatalf("error echoes the response: %v", err)
		}
	}
}

// A11-1: a 307 must not replay the X-Gotify-Key header to another host.
func TestGotifyDoesNotFollowRedirects(t *testing.T) {
	origin, target := vendorRedirector(t)
	conf := cfg(t, map[string]any{"server": origin, "token": "app-token-secret"})
	err := (gotifyChannel{}).Send(context.Background(), conf, vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "307") {
		t.Fatalf("err = %v, want HTTP 307", err)
	}
	if target.Hits != 0 {
		t.Fatalf("redirect target received the token: %+v", target)
	}
}

func TestGotifyValidate(t *testing.T) {
	ch := gotifyChannel{}
	if ch.Type() != "gotify" {
		t.Fatalf("Type = %q", ch.Type())
	}
	valid := []string{
		`{"server": "https://gotify.example.com", "token": "A1"}`,
		`{"server": "http://10.0.0.2:8080/gotify", "token": "A1", "priority": 0}`,
		`{"server": "https://gotify.example.com", "token": "A1", "priority": 10}`,
	}
	for _, raw := range valid {
		if err := ch.Validate(json.RawMessage(raw)); err != nil {
			t.Errorf("%s rejected: %v", raw, err)
		}
	}
	invalid := map[string]string{
		"missing server":    `{"token": "A1"}`,
		"server not a url":  `{"server": "gotify", "token": "A1"}`,
		"server no host":    `{"server": "http://:8080", "token": "A1"}`,
		"missing token":     `{"server": "https://gotify.example.com"}`,
		"token with space":  `{"server": "https://gotify.example.com", "token": "A 1"}`,
		"token with ctrl":   `{"server": "https://gotify.example.com", "token": "A1\r\nX-Evil: 1"}`,
		"priority too high": `{"server": "https://gotify.example.com", "token": "A1", "priority": 11}`,
		"priority negative": `{"server": "https://gotify.example.com", "token": "A1", "priority": -1}`,
		"case variant key":  `{"server": "https://gotify.example.com", "TOKEN": "A1"}`,
		"not json":          `nope`,
	}
	for name, raw := range invalid {
		if err := ch.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got, ok := Get("gotify"); !ok || got.Type() != "gotify" {
		t.Fatal("gotify channel is not registered")
	}
}
