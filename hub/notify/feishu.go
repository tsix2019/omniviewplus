package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// Feishu custom bot.
// Docs: https://open.feishu.cn/document/client-docs/bot-v3/add-custom-bot
type feishu struct{}

type feishuConfig struct {
	Webhook string `json:"webhook"`
	Secret  string `json:"secret"`
}

type feishuBody struct {
	Timestamp string `json:"timestamp,omitempty"` // seconds, as a string
	Sign      string `json:"sign,omitempty"`
	MsgType   string `json:"msg_type"`
	Content   struct {
		Text string `json:"text"`
	} `json:"content"`
}

func init() { Register(feishu{}) }

func (feishu) Type() string { return "feishu" }

func (feishu) Validate(raw json.RawMessage) error {
	var c feishuConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	return validateHTTPURL("webhook", c.Webhook)
}

// feishuSign follows the official algorithm: the key is "<timestamp>\n<secret>"
// and the signed message is empty.
func feishuSign(secret string, timestamp int64) string {
	key := strconv.FormatInt(timestamp, 10) + "\n" + secret
	h := hmac.New(sha256.New, []byte(key))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func (f feishu) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c feishuConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	var body feishuBody
	body.MsgType = "text"
	body.Content.Text = truncateBytes(msg.Text(), 16000) // the request body limit is 20 KB
	if c.Secret != "" {
		ts := msg.signTime().Unix()
		body.Timestamp = strconv.FormatInt(ts, 10)
		body.Sign = feishuSign(c.Secret, ts)
	}
	status, resp, err := postJSON(ctx, c.Webhook, nil, body)
	if err != nil {
		return fmt.Errorf("feishu: %w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("feishu: http %d", status)
	}
	var r struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(resp, &r); err != nil {
		return fmt.Errorf("feishu: unexpected response")
	}
	if r.Code != 0 {
		return fmt.Errorf("feishu: code %d: %s", r.Code, vendorErrMsg(r.Msg, c.Webhook, append(vendorWebhookTokens(c.Webhook), c.Secret)...))
	}
	return nil
}
