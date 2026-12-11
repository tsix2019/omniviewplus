package notify

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// A message field a phase-1 service returns is shown to operators (Send test).
// Like the newer channels' vendorErrMsg, it is cleaned of bidi and control
// characters, and the channel's secrets are scrubbed from it, even when the
// service (or something answering in its place) repeats them.
func TestPhase1VendorMessagesAreScrubbed(t *testing.T) {
	cases := []struct {
		typ, reply string
		config     func(base string) map[string]any
		secrets    []string
	}{
		{
			typ: "feishu", reply: `{"code":19021,"msg":"bad sign fs-sign-secret for fs-hook-token \u202eX"}`,
			config: func(base string) map[string]any {
				return map[string]any{"webhook": base + "/open-apis/bot/v2/hook/fs-hook-token", "secret": "fs-sign-secret"}
			},
			secrets: []string{"fs-sign-secret", "fs-hook-token"},
		},
		{
			typ: "wecom", reply: `{"errcode":93000,"errmsg":"invalid key wc-key-secret \u202eX"}`,
			config: func(base string) map[string]any {
				return map[string]any{"webhook": base + "/cgi-bin/webhook/send?key=wc-key-secret"}
			},
			secrets: []string{"wc-key-secret"},
		},
		{
			typ: "dingtalk", reply: `{"errcode":310000,"errmsg":"sign mismatch SECdt-sign-secret dt-access-token \u202eX"}`,
			config: func(base string) map[string]any {
				return map[string]any{"webhook": base + "/robot/send?access_token=dt-access-token", "secret": "SECdt-sign-secret"}
			},
			secrets: []string{"SECdt-sign-secret", "dt-access-token"},
		},
		{
			typ: "telegram", reply: `{"ok":false,"description":"Unauthorized: 123456:tg-bot-token \u202eX"}`,
			config: func(base string) map[string]any {
				return map[string]any{"bot_token": "123456:tg-bot-token", "chat_id": "42", "api_base": base}
			},
			secrets: []string{"tg-bot-token"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.typ, func(t *testing.T) {
			srv, _ := captureServer(t, 200, tc.reply)
			raw, _ := json.Marshal(tc.config(srv.URL))
			err := mustChannel(t, tc.typ).Send(context.Background(), raw, sampleMsg)
			if err == nil {
				t.Fatal("send succeeded, want the service's error")
			}
			for _, leak := range append(tc.secrets, "\u202e") {
				if strings.Contains(err.Error(), leak) {
					t.Errorf("error leaks %q: %v", leak, err)
				}
			}
			if !strings.Contains(err.Error(), "***") {
				t.Errorf("error %q lost the service's message instead of scrubbing it", err)
			}
		})
	}
}

// SMTP replies are cleaned before the credentials are scrubbed, so a password
// split by a control character is still caught, and bidi controls are removed.
func TestEmailErrorIsCleanedBeforeScrubbing(t *testing.T) {
	c := emailConfig{Username: "alice-mail", Password: "s3cret-pw"}
	err := smtpFail(context.Background(), c, "auth", errors.New("535 s3cret\x00-pw \u202ealice-mail"))
	if s := err.Error(); strings.Contains(s, "s3cret") || strings.Contains(s, "alice-mail") || strings.Contains(s, "\u202e") {
		t.Errorf("error not cleaned and scrubbed: %q", s)
	}
}
