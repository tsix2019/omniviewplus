package notify

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// TestRealBots sends real messages to real group bots (plan 5, task 17). Each
// subtest is skipped unless its environment variable holds the channel config
// as JSON, for example:
//
//	OVP_REAL_FEISHU='{"webhook":"https://open.feishu.cn/open-apis/bot/v2/hook/xxxx"}'
//	OVP_REAL_DINGTALK_SIGNED='{"webhook":"https://oapi.dingtalk.com/robot/send?access_token=xxxx","secret":"SECxxxx"}'
func TestRealBots(t *testing.T) {
	cases := []struct {
		env, typ string
		signed   bool
	}{
		{"OVP_REAL_FEISHU", "feishu", false},
		{"OVP_REAL_FEISHU_SIGNED", "feishu", true},
		{"OVP_REAL_WECOM", "wecom", false},
		{"OVP_REAL_DINGTALK", "dingtalk", false},
		{"OVP_REAL_DINGTALK_SIGNED", "dingtalk", true},
	}
	for _, c := range cases {
		t.Run(c.env, func(t *testing.T) {
			raw := os.Getenv(c.env)
			if raw == "" {
				t.Skipf("%s is not set", c.env)
			}
			cfg := json.RawMessage(raw)
			ch, ok := Get(c.typ)
			if !ok {
				t.Fatalf("channel type %q is not registered", c.typ)
			}
			if err := ch.Validate(cfg); err != nil {
				t.Fatalf("config rejected: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			for _, event := range []string{EventFired, EventResolved} {
				msg := Message{
					Event: event, Severity: "critical", Title: "Disk almost full",
					Body:   "disk.usage on / is 96% (threshold 90%)\n第二行：中文、换行与符号 <&> 的显示检查",
					Device: "web-1", URL: "https://example.com/devices/1", At: time.Now(),
				}
				if err := ch.Send(ctx, cfg, msg); err != nil {
					t.Fatalf("send %s: %v", event, err)
				}
			}
			if !c.signed {
				return
			}

			// A wrong secret must come back as an error. This proves both that the
			// bot checks the signature and that the failure response is recognised.
			var m map[string]any
			if err := json.Unmarshal(cfg, &m); err != nil {
				t.Fatal(err)
			}
			secret, _ := m["secret"].(string)
			if secret == "" {
				t.Fatalf("%s must contain a secret", c.env)
			}
			m["secret"] = secret + "x"
			wrong, _ := json.Marshal(m)
			msg := Message{Event: EventFired, Severity: "info", Title: "This message must NOT arrive", At: time.Now()}
			err := ch.Send(ctx, wrong, msg)
			if err == nil {
				t.Fatal("a wrong signing secret was accepted: the failure response is not detected")
			}
			t.Logf("wrong secret rejected as expected: %v", err)
		})
	}
}
