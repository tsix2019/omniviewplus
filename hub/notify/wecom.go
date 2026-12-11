package notify

import (
	"context"
	"encoding/json"
	"fmt"
)

// WeCom (WeChat Work) group bot.
// Docs: https://developer.work.weixin.qq.com/document/path/91770
type wecom struct{}

type wecomConfig struct {
	Webhook string `json:"webhook"`
}

type wecomBody struct {
	MsgType string `json:"msgtype"`
	Text    struct {
		Content string `json:"content"`
	} `json:"text"`
}

func init() { Register(wecom{}) }

func (wecom) Type() string { return "wecom" }

func (wecom) Validate(raw json.RawMessage) error {
	var c wecomConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	return validateHTTPURL("webhook", c.Webhook)
}

func (wecom) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c wecomConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	var body wecomBody
	body.MsgType = "text"
	body.Text.Content = truncateBytes(msg.Text(), 2048) // documented limit: 2048 bytes of UTF-8
	status, resp, err := postJSON(ctx, c.Webhook, nil, body)
	if err != nil {
		return fmt.Errorf("wecom: %w", err)
	}
	return checkErrcode("wecom", status, resp, c.Webhook)
}
