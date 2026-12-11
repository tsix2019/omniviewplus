package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// PushPlus.
//
// Docs: https://www.pushplus.plus/doc/guide/api.html
// POST https://www.pushplus.plus/send, Content-Type application/json, with
// token (required), content (required), title, topic (group code; omitted =
// only to the token owner) and template ("txt" for plain text, so alert text
// is never rendered as HTML).
// Response: {"code": 200, "msg": "...", "data": "<serial>"}; code 200 means
// the request was accepted.
// Return codes: https://www.pushplus.plus/doc/guide/code.html (903 invalid token, 900 restricted, ...)
// HTTPS: https://www.pushplus.plus/doc/help/https.html
//
// The token travels in the body, and phase-1 postBytes never follows
// redirects, so a 307 cannot replay it to another host (A11-1).
type pushplusChannel struct{}

type pushplusConfig struct {
	Token string `json:"token"`
	Topic string `json:"topic"`
}

type pushplusPayload struct {
	Token    string `json:"token"`
	Title    string `json:"title"`
	Content  string `json:"content"`
	Template string `json:"template"`
	Topic    string `json:"topic,omitempty"`
}

// Overridden in tests.
var pushplusEndpoint = "https://www.pushplus.plus/send"

func init() { Register(pushplusChannel{}) }

func (pushplusChannel) Type() string { return "pushplus" }

func (pushplusChannel) Validate(raw json.RawMessage) error {
	var c pushplusConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	if c.Token == "" {
		return errors.New("token is required")
	}
	if utf8.RuneCountInString(c.Topic) > 64 { // characters, like openapi's maxLength
		return errors.New("topic must be at most 64 characters")
	}
	return nil
}

func (pushplusChannel) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c pushplusConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	title := vendorTitle(msg)
	content := strings.Join(vendorLines(msg, true, true), "\n")
	if content == "" {
		content = title // content is required
	}
	body, err := encodeJSON(pushplusPayload{
		Token: c.Token, Title: title, Content: content, Template: "txt", Topic: c.Topic,
	})
	if err != nil {
		return err
	}
	status, resp, err := vendorPost(ctx, pushplusEndpoint, "application/json", nil, body)
	if err != nil {
		return fmt.Errorf("pushplus: %w", err)
	}
	if status < 200 || status > 299 {
		return errVendorStatus("pushplus", status)
	}
	var r struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(resp, &r); err != nil {
		return errors.New("pushplus: unexpected response (not JSON)")
	}
	if r.Code != 200 {
		return fmt.Errorf("pushplus: code %d: %s", r.Code, vendorErrMsg(r.Msg, "", c.Token))
	}
	return nil
}
