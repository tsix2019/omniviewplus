package transport

import (
	"context"
	"time"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// evExtSend carries a message from Send to the loop. It is numbered apart
// from the core event kinds so the two lists cannot collide.
const evExtSend eventKind = 100

// Send writes m on the current connection once the hub has welcomed it. It
// is meant for messages that must not wait in the backfill queue (snapshots,
// log chunks). It reports false when the agent is offline, the loop has
// stopped or the loop's event queue is full. It never blocks, so the
// extension hooks may call it on the loop goroutine. Safe for concurrent use.
func (c *Client) Send(m *ovpv1.AgentMessage) bool {
	if !c.online.Load() {
		return false
	}
	select {
	case <-c.done:
		return false // checked first: after Run returns the queue is never drained
	default:
	}
	select {
	case c.events <- event{kind: evExtSend, out: m}:
		return true
	default:
		return false
	}
}

// handleExtSend writes a message posted by Send. It runs on the loop.
func (c *Client) handleExtSend(ctx context.Context, now time.Time, m *ovpv1.AgentMessage) {
	if !c.ready || c.conn == nil {
		return
	}
	if err := c.send(ctx, m); err != nil {
		c.disconnect(now, statusNone, err)
	}
}
