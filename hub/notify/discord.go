package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Discord incoming webhook.
//
// Docs: https://docs.discord.com/developers/resources/webhook#execute-webhook
// POST /webhooks/{webhook.id}/{webhook.token} with a JSON body (content,
// username, embeds, allowed_mentions); without ?wait the success response is
// 204 No Content. Errors carry a JSON {"message", "code"}.
//
// Embed limits: https://docs.discord.com/developers/resources/message#embed-object
// title 256 characters, description 4096 characters, color an integer,
// timestamp ISO 8601. An empty allowed_mentions.parse list resolves no
// mentions.
//
// The token is the webhook's last path segment, which the phase-1 masking
// hides (D16), so Validate refuses a webhook that ends in "/".
type discordChannel struct{}

type discordConfig struct {
	Webhook string `json:"webhook"`
}

type discordEmbed struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url,omitempty"`
	Color       int    `json:"color"`
	Timestamp   string `json:"timestamp,omitempty"`
}

type discordMentions struct {
	Parse []string `json:"parse"`
}

type discordPayload struct {
	Username        string          `json:"username"`
	Embeds          []discordEmbed  `json:"embeds"`
	AllowedMentions discordMentions `json:"allowed_mentions"`
}

func init() { Register(discordChannel{}) }

func (discordChannel) Type() string { return "discord" }

func (discordChannel) Validate(raw json.RawMessage) error {
	var c discordConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	return vendorCheckWebhook("webhook", c.Webhook)
}

func discordColor(msg Message) int {
	if msg.Event == EventResolved {
		return 0x30A46C // green
	}
	switch msg.Severity {
	case "critical":
		return 0xE5484D // red
	case "warning":
		return 0xF5A524 // amber
	default:
		return 0x3B82F6 // blue
	}
}

func (discordChannel) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c discordConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	// Embed titles and descriptions render Markdown: escape it (D17), then cut
	// to the limits, so an escape can only be cut off, never split open.
	lines := vendorLines(msg, false, false)
	for i, l := range lines {
		lines[i] = vendorMarkdown(l)
	}
	embed := discordEmbed{
		Title:       vendorTrunc(vendorMarkdown(vendorTitle(msg)), 256),
		Description: vendorTrunc(strings.Join(lines, "\n"), 4096),
		URL:         msg.URL,
		Color:       discordColor(msg),
	}
	if !msg.At.IsZero() {
		embed.Timestamp = msg.At.UTC().Format(time.RFC3339)
	}
	body, err := encodeJSON(discordPayload{
		Username: "OmniViewPlus",
		Embeds:   []discordEmbed{embed},
		// An empty parse list stops alert text from pinging @everyone or roles.
		AllowedMentions: discordMentions{Parse: []string{}},
	})
	if err != nil {
		return err
	}
	status, resp, err := vendorPost(ctx, c.Webhook, "application/json", nil, body)
	if err != nil {
		return fmt.Errorf("discord: %w", err)
	}
	if status >= 200 && status <= 299 {
		return nil
	}
	var r struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(resp, &r) == nil && r.Message != "" {
		return fmt.Errorf("discord: http %d: %s", status, vendorErrMsg(r.Message, c.Webhook, vendorWebhookTokens(c.Webhook)...))
	}
	return errVendorStatus("discord", status)
}
