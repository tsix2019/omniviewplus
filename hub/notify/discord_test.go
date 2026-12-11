package notify

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDiscordSend(t *testing.T) {
	srv, c := vendorServer(t, 204, "")
	conf := cfg(t, map[string]string{"webhook": srv.URL + "/api/webhooks/1/tok-secret"})

	if err := (discordChannel{}).Send(context.Background(), conf, vendorMsg); err != nil {
		t.Fatal(err)
	}
	if c.Method != "POST" || c.Path != "/api/webhooks/1/tok-secret" || c.RawQuery != "" || c.ContentType != "application/json" {
		t.Fatalf("request = %s %s?%s (%s)", c.Method, c.Path, c.RawQuery, c.ContentType)
	}
	// D17: Markdown specials are backslash-escaped.
	assertJSONBody(t, c.Body, `{
		"username": "OmniViewPlus",
		"embeds": [{
			"title": "\\[FIRING\\] CPU high",
			"description": "cpu.usage = 97.5 (\\> 90)\nDevice: web-1\nSeverity: critical",
			"url": "https://mon.example.com/alerts",
			"color": 15026253,
			"timestamp": "2027-03-01T08:30:00Z"
		}],
		"allowed_mentions": {"parse": []}
	}`)
}

func TestDiscordEscapesMarkdown(t *testing.T) {
	srv, c := vendorServer(t, 204, "")
	msg := Message{
		Event: "fired", Severity: "warning", Title: "**boom** [x](https://evil.example)",
		Body:   "# head\n<@&123> @everyone ![i](https://evil.example/i.png)\u202e",
		Device: "db_1",
	}
	if err := (discordChannel{}).Send(context.Background(), cfg(t, map[string]string{"webhook": srv.URL + "/w"}), msg); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Embeds []struct {
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"embeds"`
	}
	if err := json.Unmarshal(c.Body, &got); err != nil {
		t.Fatal(err)
	}
	if want := `\[FIRING\] \*\*boom\*\* \[x\](https://evil.example)`; got.Embeds[0].Title != want {
		t.Errorf("title = %q, want %q", got.Embeds[0].Title, want)
	}
	wantDesc := "\\# head\n\\<@&123\\> @everyone !\\[i\\](https://evil.example/i.png)\nDevice: db\\_1\nSeverity: warning"
	if got.Embeds[0].Description != wantDesc {
		t.Errorf("description = %q, want %q", got.Embeds[0].Description, wantDesc)
	}
}

func TestDiscordColorsAndOptionalFields(t *testing.T) {
	cases := []struct {
		event, severity string
		color           float64
	}{
		{"fired", "critical", 15026253}, // 0xE5484D
		{"fired", "warning", 16098596},  // 0xF5A524
		{"fired", "info", 3900150},      // 0x3B82F6
		{"escalated", "warning", 16098596},
		{"resolved", "critical", 3187820}, // 0x30A46C
		{"test", "", 3900150},
	}
	for _, tc := range cases {
		srv, c := vendorServer(t, 204, "")
		msg := Message{Event: tc.event, Severity: tc.severity, Title: "t"} // no body, device, url or time
		if err := (discordChannel{}).Send(context.Background(), cfg(t, map[string]string{"webhook": srv.URL + "/w"}), msg); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Embeds []map[string]any `json:"embeds"`
		}
		if err := json.Unmarshal(c.Body, &got); err != nil || len(got.Embeds) != 1 {
			t.Fatalf("body = %s (%v)", c.Body, err)
		}
		e := got.Embeds[0]
		if e["color"] != tc.color {
			t.Errorf("%s/%s: color = %v, want %v", tc.event, tc.severity, e["color"], tc.color)
		}
		for _, absent := range []string{"url", "timestamp"} {
			if _, ok := e[absent]; ok {
				t.Errorf("%s/%s: %q present for an empty value", tc.event, tc.severity, absent)
			}
		}
	}
}

func TestDiscordTruncatesToEmbedLimits(t *testing.T) {
	srv, c := vendorServer(t, 204, "")
	msg := vendorMsg
	msg.Title = strings.Repeat("标", 300)
	msg.Body = strings.Repeat("体", 5000)
	if err := (discordChannel{}).Send(context.Background(), cfg(t, map[string]string{"webhook": srv.URL + "/w"}), msg); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Embeds []struct {
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"embeds"`
	}
	if err := json.Unmarshal(c.Body, &got); err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(got.Embeds[0].Title); n != 256 {
		t.Errorf("title has %d runes, want 256", n)
	}
	if n := utf8.RuneCountInString(got.Embeds[0].Description); n != 4096 {
		t.Errorf("description has %d runes, want 4096", n)
	}
}

func TestDiscordErrors(t *testing.T) {
	srv, _ := vendorServer(t, 404, `{"message": "Unknown Webhook", "code": 10015}`)
	conf := cfg(t, map[string]string{"webhook": srv.URL + "/api/webhooks/1/tok-secret"})
	err := (discordChannel{}).Send(context.Background(), conf, vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "Unknown Webhook") {
		t.Fatalf("err = %v, want HTTP 404 with the vendor message", err)
	}
	if strings.Contains(err.Error(), "tok-secret") {
		t.Fatalf("error leaks the webhook token: %v", err)
	}

	// A11-4: a body that is not Discord's JSON error is never echoed, and a
	// message that repeats the token is scrubbed.
	for _, resp := range []string{"internal page: tok-secret db=10.0.0.5", `{"message": "bad token tok-secret"}`} {
		srv, _ := vendorServer(t, 500, resp)
		conf := cfg(t, map[string]string{"webhook": srv.URL + "/api/webhooks/1/tok-secret"})
		err := (discordChannel{}).Send(context.Background(), conf, vendorMsg)
		if err == nil || !strings.Contains(err.Error(), "500") {
			t.Fatalf("err = %v, want HTTP 500", err)
		}
		if strings.Contains(err.Error(), "tok-secret") || strings.Contains(err.Error(), "10.0.0.5") {
			t.Fatalf("error echoes the response: %v", err)
		}
	}
}

func TestDiscordDoesNotFollowRedirects(t *testing.T) {
	origin, target := vendorRedirector(t)
	conf := cfg(t, map[string]string{"webhook": origin + "/api/webhooks/1/tok-secret"})
	err := (discordChannel{}).Send(context.Background(), conf, vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "307") {
		t.Fatalf("err = %v, want HTTP 307", err)
	}
	if target.Hits != 0 {
		t.Fatalf("redirect target received the request: %+v", target)
	}
}

func TestDiscordValidate(t *testing.T) {
	ch := discordChannel{}
	if ch.Type() != "discord" {
		t.Fatalf("Type = %q", ch.Type())
	}
	if err := ch.Validate(cfg(t, map[string]string{"webhook": "https://discord.com/api/webhooks/1/x"})); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	for name, raw := range map[string]string{
		"missing webhook":  `{}`,
		"not a url":        `{"webhook": "discord"}`,
		"not json":         `nope`,
		"no host name":     `{"webhook": "https://:443/api/webhooks/1/x"}`,
		"trailing slash":   `{"webhook": "https://discord.com/api/webhooks/1/x/"}`,
		"no path":          `{"webhook": "https://discord.com"}`,
		"unknown field":    `{"webhook": "https://discord.com/api/webhooks/1/x", "username": "u"}`,
		"case variant key": `{"WEBHOOK": "https://discord.com/api/webhooks/1/x"}`,
	} {
		if err := ch.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got, ok := Get("discord"); !ok || got.Type() != "discord" {
		t.Fatal("discord channel is not registered")
	}
}
