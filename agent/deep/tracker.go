package deep

import (
	"crypto/sha256"
	"sync"
	"time"
)

const (
	snapshotTick   = 5 * time.Second
	snapshotMinGap = 15 * time.Second // keeps well below the hub's 6 frames/minute per kind
	snapshotMaxAge = 10 * time.Minute
)

type sentState struct {
	sum [sha256.Size]byte
	at  time.Time
}

// tracker decides when a snapshot has to be (re)sent: when it was never
// sent on this connection, when its content changed, and at least every
// snapshotMaxAge.
type tracker struct {
	mu   sync.Mutex
	sent map[string]sentState
}

func newTracker() *tracker { return &tracker{sent: map[string]sentState{}} }

func (t *tracker) due(kind string, data []byte, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.sent[kind]
	if !ok {
		return true
	}
	age := now.Sub(s.at)
	// Half a tick of slack: a tick that arrives slightly early must not push
	// the forced resend a whole tick past snapshotMaxAge.
	if age >= snapshotMaxAge-snapshotTick/2 {
		return true
	}
	return age >= snapshotMinGap && sha256.Sum256(data) != s.sum
}

func (t *tracker) mark(kind string, data []byte, now time.Time) {
	t.mu.Lock()
	t.sent[kind] = sentState{sum: sha256.Sum256(data), at: now}
	t.mu.Unlock()
}

// reset forgets everything so all snapshots are sent again (new connection).
func (t *tracker) reset() {
	t.mu.Lock()
	t.sent = map[string]sentState{}
	t.mu.Unlock()
}
