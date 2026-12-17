// Package notify delivers alert messages to user-configured channels.
package notify

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"
)

// Message events.
const (
	EventFired    = "fired"
	EventResolved = "resolved"
	EventRepeat   = "repeat"
	EventTest     = "test"
	EventSecurity = "security"
	// EventEscalated is sent once for an alert that keeps firing
	// unacknowledged longer than its rule's escalate_after_sec.
	EventEscalated = "escalated"
	// EventReport is a scheduled report (weekly or monthly summary).
	EventReport = "report"
	// EventDigest merges the non-critical alert notifications of one channel
	// over its digest_sec into one message (phase 6). Channels render it
	// like a fired alert.
	EventDigest = "digest"
)

// Message is one notification, independent of any channel format.
type Message struct {
	Event    string // fired | resolved | repeat | escalated | test | security | report | digest
	Severity string
	Title    string
	Body     string // plain text, may span lines
	Device   string
	URL      string // link into the panel; empty when public_url is empty
	At       time.Time
	AlertID  int64  // the alert this message is about; 0 for test, security and digest messages
	HTML     string // optional HTML body; only the email channel uses it (reports)
	Lang     string // language of a digest: "zh-CN" or "en"; empty means English. Digests and reports set it; a report's time line follows it.

	// attemptAt is the time of the current delivery attempt, set by the
	// dispatcher for each attempt. Channels that sign requests with a
	// timestamp (Feishu, DingTalk) use it through signTime: their bots
	// reject a timestamp more than an hour off, and At can be older than
	// that when a message waited in a queue or between retries.
	attemptAt time.Time
}

// signTime is the timestamp a signed request must carry: the attempt time,
// or At when the message did not come through the dispatcher.
func (m Message) signTime() time.Time {
	if !m.attemptAt.IsZero() {
		return m.attemptAt
	}
	return m.At
}

// Channel is one notification channel type. Implementations are stateless;
// the per-channel settings arrive as the decrypted JSON config. A type that
// needs state (the app channel holds the store) is not registered globally
// but added to one dispatcher with Dispatcher.Use.
type Channel interface {
	Type() string
	Validate(config json.RawMessage) error
	Send(ctx context.Context, config json.RawMessage, msg Message) error
}

var (
	regMu    sync.RWMutex
	registry = map[string]Channel{}
)

// Register makes a channel type available. Channel files call it from init().
// It panics when the type is already registered, like database/sql.Register.
func Register(c Channel) {
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := registry[c.Type()]; dup {
		panic("notify: Register called twice for channel type " + c.Type())
	}
	registry[c.Type()] = c
}

// Get returns the channel implementation for a type name.
func Get(typ string) (Channel, bool) {
	regMu.RLock()
	c, ok := registry[typ]
	regMu.RUnlock()
	return c, ok
}

// Types lists the registered type names in ascending order.
func Types() []string {
	regMu.RLock()
	out := make([]string, 0, len(registry))
	for t := range registry {
		out = append(out, t)
	}
	regMu.RUnlock()
	sort.Strings(out)
	return out
}
