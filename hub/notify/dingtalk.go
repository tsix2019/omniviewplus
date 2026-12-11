package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
)

// DingTalk custom robot.
// Docs: https://open.dingtalk.com/document/orgapp/custom-robots-send-group-messages
// and https://open.dingtalk.com/document/robots/customize-robot-security-settings
type dingtalk struct{}

type dingtalkConfig struct {
	Webhook string `json:"webhook"`
	Secret  string `json:"secret"`
}

type dingtalkBody struct {
	MsgType string `json:"msgtype"`
	Text    struct {
		Content string `json:"content"`
	} `json:"text"`
}

func init() { Register(dingtalk{}) }

func (dingtalk) Type() string { return "dingtalk" }

func (dingtalk) Validate(raw json.RawMessage) error {
	var c dingtalkConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	return validateHTTPURL("webhook", c.Webhook)
}

// dingtalkSign follows the official algorithm: HMAC-SHA256 keyed with the secret
// over "<timestamp in ms>\n<secret>", then Base64. URL encoding happens when the
// value is added to the query string.
func dingtalkSign(secret string, timestampMS int64) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(strconv.FormatInt(timestampMS, 10) + "\n" + secret))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func (dingtalk) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c dingtalkConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	target := c.Webhook
	if c.Secret != "" {
		u, err := url.Parse(c.Webhook)
		if err != nil {
			return errors.New("dingtalk: invalid webhook")
		}
		ts := msg.signTime().UnixMilli()
		q := u.Query()
		q.Set("timestamp", strconv.FormatInt(ts, 10))
		q.Set("sign", dingtalkSign(c.Secret, ts))
		u.RawQuery = q.Encode()
		target = u.String()
	}
	var body dingtalkBody
	body.MsgType = "text"
	body.Text.Content = truncateBytes(msg.Text(), 16000)
	status, resp, err := postJSON(ctx, target, nil, body)
	if err != nil {
		return fmt.Errorf("dingtalk: %w", err)
	}
	return checkErrcode("dingtalk", status, resp, target, c.Webhook, c.Secret)
}
