package ingest

import (
	"context"
	"sync"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// session is one authenticated agent connection.
type session struct {
	hub      *Hub
	deviceID int64
	conn     *websocket.Conn
	ctx      context.Context
	lim      *limiter  // read loop only
	writes   writeGate // bounded store writes (inventory, snapshots)

	cfgMu    sync.Mutex // serializes loading, recording and sending a Config
	pmu      sync.Mutex
	probeIDs map[int64]struct{} // probes in the last Config sent on this connection
}

// send writes one message. It is safe for concurrent use.
func (s *session) send(m *ovpv1.HubMessage) bool {
	data, err := proto.Marshal(m)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(s.ctx, writeTimeout)
	defer cancel()
	return s.conn.Write(ctx, websocket.MessageBinary, data) == nil
}

// close starts a close handshake without blocking the caller. The read loop
// ends as soon as the peer answers or the connection drops.
func (s *session) close(code int, reason string) {
	go s.conn.Close(websocket.StatusCode(code), reason)
}

func (s *session) setProbes(ids []int64) {
	m := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		m[id] = struct{}{}
	}
	s.pmu.Lock()
	s.probeIDs = m
	s.pmu.Unlock()
}

// knownProbe reports whether a probe was part of the last Config sent to
// this agent. Results for other probe ids are ignored.
func (s *session) knownProbe(id int64) bool {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	_, ok := s.probeIDs[id]
	return ok
}

// pingLoop sends a WebSocket ping every ovpv1.PingInterval and drops the
// connection when no pong arrives within ovpv1.PingTimeout.
func (s *session) pingLoop() {
	t := s.hub.o.Clock.NewTicker(ovpv1.PingInterval)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C():
			ctx, cancel := context.WithTimeout(s.ctx, ovpv1.PingTimeout)
			err := s.conn.Ping(ctx)
			cancel()
			if err != nil {
				s.conn.CloseNow()
				return
			}
		}
	}
}

// readLoop handles frames until the connection ends.
func (s *session) readLoop() {
	for {
		typ, data, err := s.conn.Read(s.ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageBinary {
			s.conn.Close(websocket.StatusUnsupportedData, "binary frames only")
			return
		}
		var m ovpv1.AgentMessage
		if err := proto.Unmarshal(data, &m); err != nil {
			s.conn.Close(websocket.StatusPolicyViolation, "malformed frame")
			return
		}
		code, reason := s.handle(s.hub.o.Clock.Now(), &m)
		if s.hub.frameDone != nil {
			s.hub.frameDone()
		}
		if code != 0 {
			s.conn.Close(websocket.StatusCode(code), reason)
			return
		}
	}
}
