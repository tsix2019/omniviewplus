package notify

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func usePushplusServer(t *testing.T, status int, response string) *vendorCapture {
	t.Helper()
	srv, c := vendorServer(t, status, response)
	old := pushplusEndpoint
	pushplusEndpoint = srv.URL + "/send"
	t.Cleanup(func() { pushplusEndpoint = old })
	return c
}

func TestPushplusSend(t *testing.T) {
	if pushplusEndpoint != "https://www.pushplus.plus/send" {
		t.Fatalf("default endpoint = %q", pushplusEndpoint)
	}
	c := usePushplusServer(t, 200, `{"code": 200, "msg": "请求成功", "data": "3cbc5eab19fe512e80677540fbde332a"}`)

	conf := cfg(t, map[string]string{"token": "tok123secret", "topic": "ops"})
	if err := (pushplusChannel{}).Send(context.Background(), conf, vendorMsg); err != nil {
		t.Fatal(err)
	}
	if c.Method != "POST" || c.Path != "/send" || c.RawQuery != "" || c.ContentType != "application/json" {
		t.Fatalf("request = %s %s?%s (%s)", c.Method, c.Path, c.RawQuery, c.ContentType)
	}
	assertJSONBody(t, c.Body, `{
		"token": "tok123secret",
		"title": "[FIRING] CPU high",
		"content": "cpu.usage = 97.5 (> 90)\nDevice: web-1\nSeverity: critical\nTime: 2027-03-01T08:30:00Z\nhttps://mon.example.com/alerts",
		"template": "txt",
		"topic": "ops"
	}`)
}

func TestPushplusOmitsEmptyTopicAndNeverSendsEmptyContent(t *testing.T) {
	c := usePushplusServer(t, 200, `{"code": 200}`)
	msg := Message{Event: "test", Title: "hello"}
	if err := (pushplusChannel{}).Send(context.Background(), cfg(t, map[string]string{"token": "tok"}), msg); err != nil {
		t.Fatal(err)
	}
	assertJSONBody(t, c.Body, `{"token": "tok", "title": "[TEST] hello", "content": "[TEST] hello", "template": "txt"}`)
}

func TestPushplusErrors(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		response string
		want     string
	}{
		{"invalid token", 200, `{"code": 903, "msg": "无效的用户令牌"}`, "903"},
		{"rate limited", 200, `{"code": 900, "msg": "用户账号使用受限"}`, "900"},
		{"message echoing the token", 200, `{"code": 903, "msg": "bad token tok123secret"}`, "bad token ***"},
		{"http error", 502, `bad gateway`, "502"},
		{"not json", 200, `<html>`, "unexpected response"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			usePushplusServer(t, tc.status, tc.response)
			err := (pushplusChannel{}).Send(context.Background(), cfg(t, map[string]string{"token": "tok123secret"}), vendorMsg)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "tok123secret") {
				t.Fatalf("error leaks the token: %v", err)
			}
			// A11-4: a raw body is never echoed.
			if tc.response[0] != '{' && strings.Contains(err.Error(), tc.response) {
				t.Fatalf("error echoes the response body: %v", err)
			}
		})
	}
}

// A11-1: a 307 must not replay the body, which carries the token, to another host.
func TestPushplusDoesNotFollowRedirects(t *testing.T) {
	origin, target := vendorRedirector(t)
	old := pushplusEndpoint
	pushplusEndpoint = origin + "/send"
	t.Cleanup(func() { pushplusEndpoint = old })

	err := (pushplusChannel{}).Send(context.Background(), cfg(t, map[string]string{"token": "tok123secret"}), vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "307") {
		t.Fatalf("err = %v, want HTTP 307", err)
	}
	if target.Hits != 0 {
		t.Fatalf("redirect target received the token: %+v", target)
	}
}

func TestPushplusValidate(t *testing.T) {
	ch := pushplusChannel{}
	if ch.Type() != "pushplus" {
		t.Fatalf("Type = %q", ch.Type())
	}
	// The topic limit counts characters, like openapi's maxLength.
	for _, raw := range []string{`{"token": "abc"}`, `{"token": "abc", "topic": "ops"}`, `{"token": "abc", "topic": ""}`,
		`{"token": "abc", "topic": "` + strings.Repeat("组", 64) + `"}`} {
		if err := ch.Validate(json.RawMessage(raw)); err != nil {
			t.Errorf("%s rejected: %v", raw, err)
		}
	}
	for name, raw := range map[string]string{
		"missing token":        `{"topic": "ops"}`,
		"topic too long":       `{"token": "abc", "topic": "` + strings.Repeat("x", 65) + `"}`,
		"topic too long (CJK)": `{"token": "abc", "topic": "` + strings.Repeat("组", 65) + `"}`,
		"case variant key":     `{"Token": "abc"}`,
		"unknown field":        `{"token": "abc", "template": "html"}`,
		"not json":             `nope`,
	} {
		if err := ch.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got, ok := Get("pushplus"); !ok || got.Type() != "pushplus" {
		t.Fatal("pushplus channel is not registered")
	}
}
