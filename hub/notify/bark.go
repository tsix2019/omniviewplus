package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Bark (iOS push).
// Docs: https://github.com/Finb/bark-server/blob/master/docs/API_V2.md
type bark struct{}

type barkConfig struct {
	Server string `json:"server"`
	Key    string `json:"key"`
}

type barkBody struct {
	DeviceKey string `json:"device_key"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Level     string `json:"level"`
	Group     string `json:"group"`
	URL       string `json:"url,omitempty"`
}

func init() { Register(bark{}) }

func (bark) Type() string { return "bark" }

func (bark) Validate(raw json.RawMessage) error {
	var c barkConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	if c.Key == "" {
		return errors.New("key is required")
	}
	if c.Server != "" {
		return validateHTTPURL("server", c.Server)
	}
	return nil
}

func barkEndpoint(c barkConfig) string {
	server := c.Server
	if server == "" {
		server = "https://api.day.app"
	}
	return strings.TrimRight(server, "/") + "/push"
}

func (bark) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c barkConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	level := "active"
	if msg.Severity == "critical" && (msg.Event == EventFired || msg.Event == EventRepeat || msg.Event == EventEscalated) {
		level = "timeSensitive"
	}
	body := barkBody{DeviceKey: c.Key, Title: msg.Subject(), Body: truncateBytes(msg.Details(), 3000), Level: level, Group: "OmniViewPlus", URL: msg.URL}
	status, _, err := postJSON(ctx, barkEndpoint(c), nil, body)
	if err != nil {
		return fmt.Errorf("bark: %w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("bark: http %d", status)
	}
	return nil
}
