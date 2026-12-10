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
)

// Message is one notification, independent of any channel format.
type Message struct {
	Event    string // fired | resolved | repeat | test | security
	Severity string
	Title    string
	Body     string // plain text, may span lines
	Device   string
	URL      string // link into the panel; empty when public_url is empty
	At       time.Time
}

// Channel is one notification channel type. Implementations are stateless;
// the per-channel settings arrive as the decrypted JSON config.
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
