package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Telegram bot.
// Docs: https://core.telegram.org/bots/api#sendmessage
type telegram struct{}

type telegramConfig struct {
	BotToken string `json:"bot_token"`
	ChatID   string `json:"chat_id"`
	APIBase  string `json:"api_base"`
}

type telegramBody struct {
	ChatID             string `json:"chat_id"`
	Text               string `json:"text"`
	LinkPreviewOptions struct {
		IsDisabled bool `json:"is_disabled"`
	} `json:"link_preview_options"`
}

func init() { Register(telegram{}) }

func (telegram) Type() string { return "telegram" }

func (telegram) Validate(raw json.RawMessage) error {
	var c telegramConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	if c.BotToken == "" {
		return errors.New("bot_token is required")
	}
	if c.ChatID == "" {
		return errors.New("chat_id is required")
	}
	if c.APIBase != "" {
		return validateHTTPURL("api_base", c.APIBase)
	}
	return nil
}

func telegramEndpoint(c telegramConfig) string {
	base := c.APIBase
	if base == "" {
		base = "https://api.telegram.org"
	}
	return strings.TrimRight(base, "/") + "/bot" + c.BotToken + "/sendMessage"
}

func (telegram) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c telegramConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	var body telegramBody
	body.ChatID = c.ChatID
	body.Text = truncateBytes(msg.Text(), 4096) // the limit is 4096 characters; bytes are a safe lower bound
	body.LinkPreviewOptions.IsDisabled = true
	status, resp, err := postJSON(ctx, telegramEndpoint(c), nil, body)
	if err != nil {
		return fmt.Errorf("telegram: %w", err)
	}
	var r struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(resp, &r); err != nil {
		return fmt.Errorf("telegram: http %d", status)
	}
	if !r.OK {
		return fmt.Errorf("telegram: http %d: %s", status, vendorErrMsg(r.Description, telegramEndpoint(c), c.BotToken))
	}
	return nil
}
