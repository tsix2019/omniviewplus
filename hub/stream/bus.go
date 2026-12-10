package stream

import (
	"encoding/json"
	"log/slog"
	"sort"
	"sync"
)

// subscriberBuffer is how many events a slow subscriber may lag behind
// before the oldest ones are dropped.
const subscriberBuffer = 64

// Event is one published message. Data is JSON. The same Data slice is
// shared between all subscribers of the event and must be treated as read-only.
type Event struct {
	Topic, Name string
	Data        []byte
}

// Bus fans events out to subscribers by topic.
type Bus struct {
	mu     sync.RWMutex
	subs   map[*subscriber]struct{}
	counts map[string]int
	onSub  func(topic string)
}

type subscriber struct {
	topics map[string]struct{}
	ch     chan Event
}

// NewBus returns an empty bus ready for use.
func NewBus() *Bus {
	return &Bus{subs: map[*subscriber]struct{}{}, counts: map[string]int{}}
}

// Publish marshals data and delivers it to every subscriber of topic. It
// never blocks: a subscriber whose buffer is full loses its oldest event.
func (b *Bus) Publish(topic, name string, data any) {
	b.mu.RLock()
	n := b.counts[topic]
	b.mu.RUnlock()
	if n == 0 {
		return
	}
	// Marshal outside the lock so a slow or re-entrant MarshalJSON cannot
	// stall other publishers behind a pending writer.
	raw, err := json.Marshal(data)
	if err != nil {
		slog.Error("stream: marshal event", "topic", topic, "event", name, "err", err)
		return
	}
	ev := Event{Topic: topic, Name: name, Data: raw}
	// The read lock is held across every channel operation so that cancel
	// (which closes the channel under the write lock) can never race a send.
	b.mu.RLock()
	defer b.mu.RUnlock()
	for s := range b.subs {
		if _, ok := s.topics[topic]; !ok {
			continue
		}
		for {
			select {
			case s.ch <- ev:
			default:
				select {
				case <-s.ch: // drop the oldest
				default:
				}
				continue
			}
			break
		}
	}
}

// Subscribe returns a channel receiving the events of topics and a cancel
// function. Cancel closes the channel; it is safe to call more than once.
func (b *Bus) Subscribe(topics []string) (<-chan Event, func()) {
	s := &subscriber{topics: map[string]struct{}{}, ch: make(chan Event, subscriberBuffer)}
	for _, t := range topics {
		s.topics[t] = struct{}{}
	}
	b.mu.Lock()
	b.subs[s] = struct{}{}
	for t := range s.topics {
		b.counts[t]++
	}
	hook := b.onSub
	b.mu.Unlock()

	if hook != nil {
		for t := range s.topics {
			hook(t)
		}
	}

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, s)
			for t := range s.topics {
				if b.counts[t]--; b.counts[t] <= 0 {
					delete(b.counts, t)
				}
			}
			close(s.ch)
			b.mu.Unlock()
		})
	}
	return s.ch, cancel
}

// HasSubscribers reports whether anyone is subscribed to topic.
func (b *Bus) HasSubscribers(topic string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.counts[topic] > 0
}

// Topics returns the topics that currently have subscribers, sorted.
func (b *Bus) Topics() []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]string, 0, len(b.counts))
	for t := range b.counts {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// OnSubscribe registers fn to be called (outside the bus lock) once per
// topic of every new subscription. Only one hook is kept.
func (b *Bus) OnSubscribe(fn func(topic string)) {
	b.mu.Lock()
	b.onSub = fn
	b.mu.Unlock()
}
