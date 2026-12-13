// Package relay is the push relay: it receives minimal alert notifications
// from OmniViewPlus hubs and forwards them to APNs and FCM. It writes nothing
// to disk and never logs titles, bodies or data, only the provider, the
// result and the first 8 hex digits of the SHA-256 of the push token.
package relay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	// MaxMessages is the most messages one request may carry.
	MaxMessages = 100
	// MaxBodyBytes caps the request body.
	MaxBodyBytes = 256 << 10

	ProviderAPNs = "apns"
	ProviderFCM  = "fcm"

	ResultInvalidToken  = "invalid_token"
	ResultRateLimited   = "rate_limited"
	ResultProviderError = "provider_error"

	maxTitleBytes    = 256
	maxBodyTextBytes = 1024
	maxDataKeys      = 8
	maxDataValue     = 256
	maxCollapseKey   = 64
	maxFCMToken      = 4096
)

var (
	// ErrInvalidToken means the push token will never work again; the hub
	// drops it.
	ErrInvalidToken = errors.New("relay: push token is invalid")
	// ErrThrottled means the provider asked to slow down for this token.
	ErrThrottled = errors.New("relay: provider throttled the message")

	errInvalidMessage = errors.New("relay: invalid message")

	apnsTokenRe = regexp.MustCompile(`^[0-9a-fA-F]{32,200}$`)
	dataKeyRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

// Message is one push, as a hub sends it.
type Message struct {
	Provider    string            `json:"provider"`
	Token       string            `json:"token"`
	Env         string            `json:"env"`
	Title       string            `json:"title"`
	Body        string            `json:"body"`
	Severity    string            `json:"severity"`
	Data        map[string]string `json:"data"`
	CollapseKey string            `json:"collapse_key"`
}

// Request is the body of POST /v1/push.
type Request struct {
	Messages []Message `json:"messages"`
}

// Result is the outcome of one message, in request order.
type Result struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// Response is the body of a 200 answer to POST /v1/push.
type Response struct {
	Results []Result `json:"results"`
}

// Sender delivers messages of one provider.
type Sender interface {
	// Send delivers one checked message. It returns nil, an error wrapping
	// ErrInvalidToken or ErrThrottled, or any other error.
	Send(ctx context.Context, m *Message) error
}

// ProviderError is an error answer of APNs or FCM. Reason is the provider's
// error code; it never contains message content.
type ProviderError struct {
	Status int
	Reason string
	cause  error
}

// NewProviderError builds a ProviderError; cause is ErrInvalidToken,
// ErrThrottled or nil.
func NewProviderError(status int, reason string, cause error) *ProviderError {
	return &ProviderError{Status: status, Reason: reason, cause: cause}
}

func (e *ProviderError) Error() string {
	return fmt.Sprintf("provider answered %d %s", e.Status, e.Reason)
}

func (e *ProviderError) Unwrap() error { return e.cause }

// Check validates m and fills in defaults. A malformed token yields
// ErrInvalidToken; any other problem a different error.
func (m *Message) Check() error {
	switch m.Provider {
	case ProviderAPNs:
		if !apnsTokenRe.MatchString(m.Token) {
			return ErrInvalidToken
		}
		if m.Env == "" {
			m.Env = "production"
		}
		if m.Env != "production" && m.Env != "sandbox" {
			return errInvalidMessage
		}
	case ProviderFCM:
		if !validFCMToken(m.Token) {
			return ErrInvalidToken
		}
	default:
		return errInvalidMessage
	}
	if len(m.Title) > maxTitleBytes || len(m.Body) > maxBodyTextBytes || !utf8.ValidString(m.Title) || !utf8.ValidString(m.Body) {
		return errInvalidMessage
	}
	switch m.Severity {
	case "", "info", "warning", "critical":
	default:
		return errInvalidMessage
	}
	if len(m.Data) > maxDataKeys {
		return errInvalidMessage
	}
	for k, v := range m.Data {
		if !validDataKey(k) || len(v) > maxDataValue || !utf8.ValidString(v) {
			return errInvalidMessage
		}
	}
	if len(m.CollapseKey) > maxCollapseKey || !printableASCII(m.CollapseKey) {
		return errInvalidMessage
	}
	return nil
}

// validDataKey refuses keys outside dataKeyRe and the keys APNs and FCM
// reserve: "aps", "from", "message_type" and anything starting with
// "google" or "gcm".
func validDataKey(k string) bool {
	return dataKeyRe.MatchString(k) && k != "from" && k != "message_type" && k != "aps" &&
		!strings.HasPrefix(k, "google") && !strings.HasPrefix(k, "gcm")
}

// printableASCII reports whether s holds only ' ' to '~'. The collapse key
// becomes the apns-collapse-id header, where a control byte would turn
// into a transport error instead of a validation error.
func printableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' || s[i] > '~' {
			return false
		}
	}
	return true
}

// validFCMToken reports whether token is 1 to maxFCMToken visible ASCII
// characters. (Go's regexp caps repeat counts at 1000, so this cannot be a
// `{1,4096}` pattern.)
func validFCMToken(token string) bool {
	if len(token) == 0 || len(token) > maxFCMToken {
		return false
	}
	for i := 0; i < len(token); i++ {
		if token[i] < '!' || token[i] > '~' {
			return false
		}
	}
	return true
}

// TokenTag is all the logs ever show of a push token: the first 8 hex
// digits of its SHA-256.
func TokenTag(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:4])
}

// ResultOf maps a Send error to the result reported to the hub.
func ResultOf(err error) Result {
	switch {
	case err == nil:
		return Result{OK: true}
	case errors.Is(err, ErrInvalidToken):
		return Result{Error: ResultInvalidToken}
	case errors.Is(err, ErrThrottled):
		return Result{Error: ResultRateLimited}
	default:
		return Result{Error: ResultProviderError}
	}
}
