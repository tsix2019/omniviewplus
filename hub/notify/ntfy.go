package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// ntfy, publishing as JSON to the server root.
// Docs: https://docs.ntfy.sh/publish/#publish-as-json
type ntfy struct{}

type ntfyConfig struct {
	Server string `json:"server"`
	Topic  string `json:"topic"`
	Token  string `json:"token"`
}

type ntfyBody struct {
	Topic    string   `json:"topic"`
	Title    string   `json:"title"`
	Message  string   `json:"message"`
	Priority int      `json:"priority"`
	Tags     []string `json:"tags"`
	Click    string   `json:"click,omitempty"`
}

var ntfyTopicRE = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)

func init() { Register(ntfy{}) }

func (ntfy) Type() string { return "ntfy" }

func (ntfy) Validate(raw json.RawMessage) error {
	var c ntfyConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	if !ntfyTopicRE.MatchString(c.Topic) {
		return errors.New("topic must be 1-64 letters, digits, '-' or '_'")
	}
	if c.Server != "" {
		return validateHTTPURL("server", c.Server)
	}
	return nil
}

func ntfyEndpoint(c ntfyConfig) string {
	server := c.Server
	if server == "" {
		server = "https://ntfy.sh"
	}
	return strings.TrimRight(server, "/") + "/"
}

func (ntfy) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c ntfyConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	body := ntfyBody{Topic: c.Topic, Title: msg.Subject(), Message: truncateBytes(msg.Details(), 3000), Priority: 3, Tags: []string{"warning"}, Click: msg.URL}
	switch msg.Event {
	case EventResolved:
		body.Tags = []string{"white_check_mark"}
	case EventTest:
		body.Tags = []string{"bell"}
	case EventSecurity:
		body.Tags = []string{"lock"}
	case EventReport:
		body.Tags = []string{"bar_chart"}
	}
	if msg.Event != EventResolved {
		switch msg.Severity {
		case "critical":
			body.Priority = 5
		case "warning":
			body.Priority = 4
		}
	}
	var header http.Header
	if c.Token != "" {
		header = http.Header{"Authorization": {"Bearer " + c.Token}}
	}
	status, _, err := postJSON(ctx, ntfyEndpoint(c), header, body)
	if err != nil {
		return fmt.Errorf("ntfy: %w", err)
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("ntfy: http %d", status)
	}
	return nil
}
