package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
)

// Generic webhook: OmniViewPlus's own JSON format, optionally signed.
type webhook struct{}

type webhookConfig struct {
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

type webhookBody struct {
	Event    string `json:"event"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Device   string `json:"device"`
	URL      string `json:"url"`
	At       int64  `json:"at"` // Unix milliseconds
}

func init() { Register(webhook{}) }

func (webhook) Type() string { return "webhook" }

func (webhook) Validate(raw json.RawMessage) error {
	var c webhookConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	return validateHTTPURL("url", c.URL)
}

func (webhook) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c webhookConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	body, err := encodeJSON(webhookBody{Event: msg.Event, Severity: msg.Severity, Title: msg.Title, Body: msg.Body,
		Device: msg.Device, URL: msg.URL, At: msg.At.UnixMilli()})
	if err != nil {
		return err
	}
	var header http.Header
	if c.Secret != "" {
		mac := hmac.New(sha256.New, []byte(c.Secret))
		mac.Write(body)
		header = http.Header{"X-OVP-Signature": {"sha256=" + hex.EncodeToString(mac.Sum(nil))}}
	}
	status, _, err := postBytes(ctx, c.URL, header, body)
	if err != nil {
		return fmt.Errorf("webhook: %w", err)
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("webhook: http %d", status)
	}
	return nil
}
