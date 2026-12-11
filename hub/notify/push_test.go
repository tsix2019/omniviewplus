package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const sampleDetailsJSON = `No report for 95s (threshold 90s)\nDevice: web-1\nTime: 2027-01-15 08:00:00 UTC`

func TestBarkSend(t *testing.T) {
	ch := mustChannel(t, "bark")
	srv, got := captureServer(t, 200, `{"code":200,"message":"success","timestamp":1800000000}`)
	cfg := json.RawMessage(`{"server":"` + srv.URL + `/","key":"K"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/push" {
		t.Fatalf("unexpected request line: %s %s", req.Method, req.Path)
	}
	want := `{"device_key":"K","title":"[CRITICAL] Device offline: web-1","body":"` + sampleDetailsJSON +
		`","level":"timeSensitive","group":"OmniViewPlus","url":"https://mon.example.com/devices/12"}`
	if req.Body != want {
		t.Fatalf("body:\n got %s\nwant %s", req.Body, want)
	}

	// A critical escalation is as urgent as the first firing.
	for _, ev := range []string{EventRepeat, EventEscalated} {
		m := sampleMsg
		m.Event = ev
		if err := ch.Send(context.Background(), cfg, m); err != nil {
			t.Fatal(err)
		}
		if b := recv(t, got).Body; !strings.Contains(b, `"level":"timeSensitive"`) {
			t.Fatalf("%s body has no timeSensitive level: %s", ev, b)
		}
	}

	resolved := sampleMsg
	resolved.Event, resolved.URL = EventResolved, ""
	if err := ch.Send(context.Background(), cfg, resolved); err != nil {
		t.Fatal(err)
	}
	want = `{"device_key":"K","title":"[RESOLVED] Device offline: web-1","body":"` + sampleDetailsJSON + `","level":"active","group":"OmniViewPlus"}`
	if b := recv(t, got).Body; b != want {
		t.Fatalf("resolved body:\n got %s\nwant %s", b, want)
	}
}

func TestBarkDefaultsAndErrors(t *testing.T) {
	ch := mustChannel(t, "bark")
	if got := barkEndpoint(barkConfig{Key: "K"}); got != "https://api.day.app/push" {
		t.Errorf("default endpoint = %q", got)
	}
	srv, _ := captureServer(t, 400, `{"code":400,"message":"failed to get device token: failed to get [x] device token from database","timestamp":1}`)
	err := ch.Send(context.Background(), json.RawMessage(`{"server":"`+srv.URL+`","key":"x"}`), sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("http 400 not reported: %v", err)
	}
	if strings.Contains(err.Error(), "device token") || strings.Contains(err.Error(), `"key":"x"`) {
		t.Fatalf("bark response text or key leaked into error: %v", err)
	}
	deadBark := httptest.NewServer(http.NotFoundHandler())
	deadBarkURL := deadBark.URL
	deadBark.Close()
	if err := ch.Send(context.Background(), json.RawMessage(`{"server":"`+deadBarkURL+`","key":"SECRETKEY"}`), sampleMsg); err == nil || strings.Contains(err.Error(), "SECRETKEY") {
		t.Fatalf("connection error missing or leaking the device key: %v", err)
	}
	for _, bad := range []string{`{}`, `{"key":""}`, `{"server":"ftp://x","key":"K"}`} {
		if err := ch.Validate(json.RawMessage(bad)); err == nil {
			t.Errorf("accepted config %s", bad)
		}
	}
	if err := ch.Validate(json.RawMessage(`{"key":"K"}`)); err != nil {
		t.Errorf("config without server rejected: %v", err)
	}
}

func TestTelegramSend(t *testing.T) {
	ch := mustChannel(t, "telegram")
	srv, got := captureServer(t, 200, `{"ok":true,"result":{"message_id":1}}`)
	cfg := json.RawMessage(`{"bot_token":"123:ABC","chat_id":"-100123","api_base":"` + srv.URL + `"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/bot123:ABC/sendMessage" {
		t.Fatalf("unexpected request line: %s %s", req.Method, req.Path)
	}
	want := `{"chat_id":"-100123","text":"` + sampleTextJSON + `","link_preview_options":{"is_disabled":true}}`
	if req.Body != want {
		t.Fatalf("body:\n got %s\nwant %s", req.Body, want)
	}
}

func TestTelegramDefaultsAndErrors(t *testing.T) {
	ch := mustChannel(t, "telegram")
	if got := telegramEndpoint(telegramConfig{BotToken: "123:ABC", ChatID: "1"}); got != "https://api.telegram.org/bot123:ABC/sendMessage" {
		t.Errorf("default endpoint = %q", got)
	}
	srv, _ := captureServer(t, 400, `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`)
	err := ch.Send(context.Background(), json.RawMessage(`{"bot_token":"123:ABC","chat_id":"1","api_base":"`+srv.URL+`"}`), sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "chat not found") {
		t.Fatalf("description not reported: %v", err)
	}
	if strings.Contains(err.Error(), "123:ABC") {
		t.Fatalf("bot token leaked into error: %v", err)
	}

	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	err = ch.Send(context.Background(), json.RawMessage(`{"bot_token":"123:ABC","chat_id":"1","api_base":"`+deadURL+`"}`), sampleMsg)
	if err == nil || strings.Contains(err.Error(), "123:ABC") {
		t.Fatalf("connection error missing or leaking the bot token: %v", err)
	}
	for _, bad := range []string{`{"chat_id":"1"}`, `{"bot_token":"t"}`, `{"bot_token":"t","chat_id":"1","api_base":"nope"}`} {
		if err := ch.Validate(json.RawMessage(bad)); err == nil {
			t.Errorf("accepted config %s", bad)
		}
	}
}

func TestNtfySend(t *testing.T) {
	ch := mustChannel(t, "ntfy")
	srv, got := captureServer(t, 200, `{"id":"xE73Iyuabi","time":1800000000,"event":"message","topic":"ovp"}`)
	cfg := json.RawMessage(`{"server":"` + srv.URL + `","topic":"ovp","token":"tk_x"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/" || req.Header.Get("Authorization") != "Bearer tk_x" {
		t.Fatalf("unexpected request: %s %s auth=%q", req.Method, req.Path, req.Header.Get("Authorization"))
	}
	want := `{"topic":"ovp","title":"[CRITICAL] Device offline: web-1","message":"` + sampleDetailsJSON +
		`","priority":5,"tags":["warning"],"click":"https://mon.example.com/devices/12"}`
	if req.Body != want {
		t.Fatalf("body:\n got %s\nwant %s", req.Body, want)
	}

	// No token: no Authorization header. Resolved: default priority and a check mark.
	resolved := sampleMsg
	resolved.Event, resolved.URL = EventResolved, ""
	if err := ch.Send(context.Background(), json.RawMessage(`{"server":"`+srv.URL+`","topic":"ovp"}`), resolved); err != nil {
		t.Fatal(err)
	}
	req = recv(t, got)
	if _, has := req.Header["Authorization"]; has {
		t.Error("Authorization sent without a token")
	}
	want = `{"topic":"ovp","title":"[RESOLVED] Device offline: web-1","message":"` + sampleDetailsJSON + `","priority":3,"tags":["white_check_mark"]}`
	if req.Body != want {
		t.Fatalf("resolved body:\n got %s\nwant %s", req.Body, want)
	}
}

func TestNtfyDefaultsAndErrors(t *testing.T) {
	ch := mustChannel(t, "ntfy")
	if got := ntfyEndpoint(ntfyConfig{Topic: "ovp"}); got != "https://ntfy.sh/" {
		t.Errorf("default endpoint = %q", got)
	}
	srv, _ := captureServer(t, 403, `{"code":40301,"http":403,"error":"forbidden"}`)
	err := ch.Send(context.Background(), json.RawMessage(`{"server":"`+srv.URL+`","topic":"ovp"}`), sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("http 403 not reported: %v", err)
	}
	srv403, _ := captureServer(t, 403, `{"error":"forbidden"}`)
	err = ch.Send(context.Background(), json.RawMessage(`{"server":"`+srv403.URL+`","topic":"ovp","token":"tk_secret"}`), sampleMsg)
	if err == nil || strings.Contains(err.Error(), "tk_secret") {
		t.Fatalf("http error missing or leaking the token: %v", err)
	}
	deadNtfy := httptest.NewServer(http.NotFoundHandler())
	deadNtfyURL := deadNtfy.URL
	deadNtfy.Close()
	err = ch.Send(context.Background(), json.RawMessage(`{"server":"`+deadNtfyURL+`","topic":"ovp","token":"tk_secret"}`), sampleMsg)
	if err == nil || strings.Contains(err.Error(), "tk_secret") {
		t.Fatalf("connection error missing or leaking the token: %v", err)
	}
	for _, bad := range []string{`{}`, `{"topic":"has space"}`, `{"topic":"a/b"}`, `{"topic":"ovp","server":"nope"}`} {
		if err := ch.Validate(json.RawMessage(bad)); err == nil {
			t.Errorf("accepted config %s", bad)
		}
	}
}

func TestWebhookSend(t *testing.T) {
	ch := mustChannel(t, "webhook")
	srv, got := captureServer(t, 204, ``)
	const wantBody = `{"event":"fired","severity":"critical","title":"Device offline: web-1","body":"No report for 95s (threshold 90s)","device":"web-1","url":"https://mon.example.com/devices/12","at":1800000000000}`

	cfg := json.RawMessage(`{"url":"` + srv.URL + `/hook","secret":"whsec"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/hook" || req.Body != wantBody {
		t.Fatalf("unexpected request: %s %s\n%s", req.Method, req.Path, req.Body)
	}
	if sig := req.Header.Get("X-OVP-Signature"); sig != "sha256=f4aed40bed397c056cb6a8bc86a81a64a6633fa0d5f9e7a0ae30d4b890a0bf84" {
		t.Fatalf("signature = %q", sig)
	}

	if err := ch.Send(context.Background(), json.RawMessage(`{"url":"`+srv.URL+`/hook"}`), sampleMsg); err != nil {
		t.Fatal(err)
	}
	if _, has := recv(t, got).Header["X-Ovp-Signature"]; has {
		t.Error("signature sent without a secret")
	}

	srv500, _ := captureServer(t, 500, `boom`)
	if err := ch.Send(context.Background(), json.RawMessage(`{"url":"`+srv500.URL+`"}`), sampleMsg); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("http 500 not reported: %v", err)
	}
	srv500s, _ := captureServer(t, 500, `boom`)
	err := ch.Send(context.Background(), json.RawMessage(`{"url":"`+srv500s.URL+`","secret":"whsec"}`), sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "500") || strings.Contains(err.Error(), "whsec") {
		t.Fatalf("signed http 500 missing or leaking the secret: %v", err)
	}
	deadHook := httptest.NewServer(http.NotFoundHandler())
	deadHookURL := deadHook.URL
	deadHook.Close()
	err = ch.Send(context.Background(), json.RawMessage(`{"url":"`+deadHookURL+`","secret":"whsec"}`), sampleMsg)
	if err == nil || strings.Contains(err.Error(), "whsec") {
		t.Fatalf("connection error missing or leaking the secret: %v", err)
	}
	if err := ch.Validate(json.RawMessage(`{"url":"mailto:x@y"}`)); err == nil {
		t.Error("non-http URL accepted")
	}
}
