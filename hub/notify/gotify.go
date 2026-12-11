package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Gotify.
//
// Docs: https://gotify.net/docs/pushmsg
// POST <server>/message with the application token in the X-Gotify-Key
// header; only message is required, title and priority are optional.
//
// API spec (createMessage): https://github.com/gotify/server/blob/master/docs/spec.json
// application/json body {"title", "message", "priority"}; priority is an
// integer and defaults to the application's priority when omitted. Success is
// 200; an invalid token gets 401/403 with a JSON
// {"error", "errorCode", "errorDescription"}.
//
// The token travels in a header, and phase-1 postBytes never follows
// redirects, so a 307 cannot replay it to another host (A11-1).
type gotifyChannel struct{}

type gotifyConfig struct {
	Server   string `json:"server"`
	Token    string `json:"token"`
	Priority *int   `json:"priority"` // nil = map from severity
}

type gotifyPayload struct {
	Title    string `json:"title"`
	Message  string `json:"message"`
	Priority int    `json:"priority"`
}

// gotifyTokenRE keeps the token a valid header value: visible ASCII only.
var gotifyTokenRE = regexp.MustCompile(`^[\x21-\x7e]{1,256}$`)

func init() { Register(gotifyChannel{}) }

func (gotifyChannel) Type() string { return "gotify" }

func (gotifyChannel) Validate(raw json.RawMessage) error {
	var c gotifyConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	if err := vendorCheckURL("server", c.Server); err != nil {
		return err
	}
	if c.Token == "" {
		return errors.New("token is required")
	}
	if !gotifyTokenRE.MatchString(c.Token) {
		return errors.New("token must be 1-256 visible ASCII characters")
	}
	if c.Priority != nil && (*c.Priority < 0 || *c.Priority > 10) {
		return errors.New("priority must be between 0 and 10")
	}
	return nil
}

// gotifyPriority maps a message to a Gotify priority when none is configured:
// critical 8 (high), warning 5 (normal), anything else and all resolved
// messages 2 (low).
func gotifyPriority(msg Message) int {
	if msg.Event == EventResolved {
		return 2
	}
	switch msg.Severity {
	case "critical":
		return 8
	case "warning":
		return 5
	default:
		return 2
	}
}

// gotifyEndpoint appends "message" to the server's path, which may carry a
// sub-path (a reverse proxy prefix) with or without a trailing slash.
func gotifyEndpoint(server string) string {
	u, err := url.Parse(server)
	if err != nil {
		return strings.TrimRight(server, "/") + "/message"
	}
	return u.JoinPath("message").String()
}

func (gotifyChannel) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c gotifyConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	if !gotifyTokenRE.MatchString(c.Token) {
		return errors.New("gotify: invalid token")
	}
	priority := gotifyPriority(msg)
	if c.Priority != nil {
		priority = *c.Priority
	}
	title := vendorTitle(msg)
	message := strings.Join(vendorLines(msg, true, true), "\n")
	if message == "" {
		message = title // message is the only required field
	}
	body, err := encodeJSON(gotifyPayload{Title: title, Message: message, Priority: priority})
	if err != nil {
		return err
	}
	endpoint := gotifyEndpoint(c.Server)
	status, resp, err := vendorPost(ctx, endpoint, "application/json", map[string]string{"X-Gotify-Key": c.Token}, body)
	if err != nil {
		return fmt.Errorf("gotify: %w", err)
	}
	if status >= 200 && status <= 299 {
		return nil
	}
	var r struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"errorDescription"`
	}
	if json.Unmarshal(resp, &r) == nil && (r.Error != "" || r.ErrorDescription != "") {
		text := r.Error
		if r.ErrorDescription != "" {
			text = strings.TrimPrefix(text+": "+r.ErrorDescription, ": ")
		}
		return fmt.Errorf("gotify: http %d: %s", status, vendorErrMsg(text, endpoint, c.Token))
	}
	return errVendorStatus("gotify", status)
}
