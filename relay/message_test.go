package relay

import (
	"errors"
	"strings"
	"testing"
)

const hexToken = "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899"

func valid() Message {
	return Message{Provider: ProviderAPNs, Token: hexToken, Title: "t", Body: "b", Severity: "critical",
		Data: map[string]string{"alert_id": "9", "hub": "abc", "event": "fired"}, CollapseKey: "alert-9"}
}

func TestCheckAcceptsAndDefaults(t *testing.T) {
	m := valid()
	if err := m.Check(); err != nil || m.Env != "production" {
		t.Fatalf("Check = %v, env %q", err, m.Env)
	}
	f := Message{Provider: ProviderFCM, Token: "dQw4w9WgXcQ:APA91bH-x_y", Title: "t", Body: "b"}
	if err := f.Check(); err != nil || f.Env != "" {
		t.Fatalf("fcm Check = %v, env %q", err, f.Env)
	}
}

func TestCheckRejects(t *testing.T) {
	invalidToken := map[string]func(*Message){
		"apns not hex": func(m *Message) { m.Token = strings.Repeat("z", 64) },
		"apns short":   func(m *Message) { m.Token = "abcd" },
		"fcm space":    func(m *Message) { m.Provider, m.Token = ProviderFCM, "a b" },
		"fcm too long": func(m *Message) { m.Provider, m.Token = ProviderFCM, strings.Repeat("a", 4097) },
		"empty token":  func(m *Message) { m.Token = "" },
	}
	for name, mutate := range invalidToken {
		m := valid()
		mutate(&m)
		if err := m.Check(); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: err = %v; want ErrInvalidToken", name, err)
		}
	}
	other := map[string]func(*Message){
		"provider": func(m *Message) { m.Provider = "pigeon" },
		"env":      func(m *Message) { m.Env = "staging" },
		"title":    func(m *Message) { m.Title = strings.Repeat("x", 257) },
		"body":     func(m *Message) { m.Body = strings.Repeat("x", 1025) },
		"utf-8":    func(m *Message) { m.Body = "\xff" },
		"severity": func(m *Message) { m.Severity = "loud" },
		"too many keys": func(m *Message) {
			m.Data = map[string]string{"a": "", "b": "", "c": "", "d": "", "e": "", "f": "", "g": "", "h": "", "i": ""}
		},
		"key from":      func(m *Message) { m.Data = map[string]string{"from": "x"} },
		"key aps":       func(m *Message) { m.Data = map[string]string{"aps": "x"} },
		"key google.":   func(m *Message) { m.Data = map[string]string{"google.x": "x"} },
		"key uppercase": func(m *Message) { m.Data = map[string]string{"Hub": "x"} },
		"long value":    func(m *Message) { m.Data = map[string]string{"hub": strings.Repeat("x", 257)} },
		"collapse key":  func(m *Message) { m.CollapseKey = strings.Repeat("x", 65) },
		"key google":    func(m *Message) { m.Data = map[string]string{"googlex": "x"} },
		"key gcm":       func(m *Message) { m.Data = map[string]string{"gcm_id": "x"} },
		"collapse ctl":  func(m *Message) { m.CollapseKey = "alert\r\n9" },
		"collapse utf8": func(m *Message) { m.CollapseKey = "alert-é" },
	}
	for name, mutate := range other {
		m := valid()
		mutate(&m)
		if err := m.Check(); err == nil || errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: err = %v; want a non-token error", name, err)
		}
	}
}

func TestResultOf(t *testing.T) {
	for _, c := range []struct {
		err  error
		want Result
	}{
		{nil, Result{OK: true}},
		{ErrInvalidToken, Result{Error: ResultInvalidToken}},
		{NewProviderError(410, "Unregistered", ErrInvalidToken), Result{Error: ResultInvalidToken}},
		{NewProviderError(429, "TooManyRequests", ErrThrottled), Result{Error: ResultRateLimited}},
		{NewProviderError(500, "InternalServerError", nil), Result{Error: ResultProviderError}},
		{errors.New("dial tcp: refused"), Result{Error: ResultProviderError}},
	} {
		if got := ResultOf(c.err); got != c.want {
			t.Errorf("ResultOf(%v) = %+v; want %+v", c.err, got, c.want)
		}
	}
	if s := NewProviderError(400, "BadDeviceToken", ErrInvalidToken).Error(); s != "provider answered 400 BadDeviceToken" {
		t.Errorf("Error() = %q", s)
	}
}

func TestTokenTag(t *testing.T) {
	a, b := TokenTag("token-a"), TokenTag("token-b")
	if len(a) != 8 || a == b || a != TokenTag("token-a") || strings.Contains(a, "token") {
		t.Fatalf("TokenTag = %q, %q", a, b)
	}
}

// The brief's `^[!-~]{1,4096}$` cannot compile (Go caps repeats at 1000):
// pin the length bounds of the replacement check.
func TestCheckFCMTokenLength(t *testing.T) {
	m := Message{Provider: ProviderFCM, Token: strings.Repeat("a", 4096), Title: "t", Body: "b"}
	if err := m.Check(); err != nil {
		t.Fatalf("4096-character token: %v", err)
	}
	m.Token = "a\x7f"
	if err := m.Check(); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("DEL in token: %v", err)
	}
}
