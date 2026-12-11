package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Slack incoming webhook.
//
// Docs: https://docs.slack.dev/messaging/sending-messages-using-incoming-webhooks/
// POST the webhook URL with Content-type application/json and {"text": "..."};
// success is HTTP 200 with the body "ok". Failures are 400/403/404 etc. with
// an error identifier such as invalid_payload or no_service as the body.
//
// Escaping: https://docs.slack.dev/messaging/formatting-message-text/
// & < > must be sent as &amp; &lt; &gt;. *text* is bold, <url> is a link.
//
// The webhook's last path segment is its secret, which the phase-1 masking
// hides (D16), so Validate refuses a webhook that ends in "/".
type slackChannel struct{}

type slackConfig struct {
	Webhook string `json:"webhook"`
}

type slackPayload struct {
	Text string `json:"text"`
}

var (
	slackEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	// slackErrorID matches Slack's error identifiers. Any other response body
	// is never echoed (A11-4): the webhook host is operator-chosen.
	slackErrorID = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
)

func init() { Register(slackChannel{}) }

func (slackChannel) Type() string { return "slack" }

func (slackChannel) Validate(raw json.RawMessage) error {
	var c slackConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	return vendorCheckWebhook("webhook", c.Webhook)
}

func (slackChannel) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c slackConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	var text strings.Builder
	text.WriteString("*" + slackEscaper.Replace(vendorTitle(msg)) + "*")
	for _, line := range vendorLines(msg, true, false) {
		text.WriteString("\n" + slackEscaper.Replace(line))
	}
	if msg.URL != "" {
		text.WriteString("\n<" + slackEscaper.Replace(msg.URL) + ">")
	}
	body, err := encodeJSON(slackPayload{Text: text.String()})
	if err != nil {
		return err
	}
	status, resp, err := vendorPost(ctx, c.Webhook, "application/json", nil, body)
	if err != nil {
		return fmt.Errorf("slack: %w", err)
	}
	if status == 200 {
		return nil
	}
	if id := strings.TrimSpace(string(resp)); slackErrorID.MatchString(id) {
		// A Slack-compatible host may echo its hook id, which is the secret.
		return fmt.Errorf("slack: http %d: %s", status, vendorErrMsg(id, c.Webhook, vendorWebhookTokens(c.Webhook)...))
	}
	return errVendorStatus("slack", status)
}
