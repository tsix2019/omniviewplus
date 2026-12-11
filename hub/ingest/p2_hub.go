package ingest

import (
	"context"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// p2State holds what v0.2 adds to the Hub.
type p2State struct {
	st   *store.Store
	snap *snapshotSink
	logs *logBroker
}

// initP2 is called once from New, after the Hub's defaults are in place.
func (h *Hub) initP2(o Options) {
	h.p2.st = o.Store
	h.p2.snap = &snapshotSink{
		st:      o.Store,
		clk:     o.Clock,
		rate:    newRateWindow(snapshotsPerMinute, snapshotRateWindow),
		on:      o.OnSnapshot,
		timeout: h.invTimeout,
		log:     h.log,
	}
	h.p2.logs = newLogBroker(o.Clock, h.sendHub, h.Online)
}

// onHelloP2 is called after a Hello was accepted and stored, before Welcome.
// UpdateDeviceHello has already stored the announced capabilities; what is
// left is ending the log streams of the device's previous connection. The
// new session is registered already, so an OpenLog in between may have sent
// its LogRequest on the new connection: the LogCancel stops that stream.
func (h *Hub) onHelloP2(deviceID int64) {
	h.p2.logs.dropDevice(deviceID, "agent reconnected", true)
}

// handleP2 consumes the v0.2 agent messages. It returns false for every
// other message so the caller continues with its own dispatch. Snapshot and
// LogChunk have their own limits and are dropped, never answered with a
// disconnect, when over them.
func (h *Hub) handleP2(s *session, m *ovpv1.AgentMessage) bool {
	deviceID := s.deviceID
	switch b := m.GetBody().(type) {
	case *ovpv1.AgentMessage_Snapshot:
		h.p2.snap.handle(s.ctx, &s.writes, deviceID, b.Snapshot)
		return true
	case *ovpv1.AgentMessage_LogChunk:
		if err := validate.LogChunk(b.LogChunk); err != nil {
			h.log.Debug("ingest: invalid log chunk", "device", deviceID, "err", err)
			return true
		}
		h.p2.logs.chunk(deviceID, b.LogChunk)
		return true
	}
	return false
}

// OpenLog asks the device's agent for a container's logs. name must be a
// valid container name (validate.ContainerName). The error is
// store.ErrNotFound for an unknown device, ErrNoCapability when the agent did
// not announce logs.container, ErrAgentOffline, ErrTooManyStreams, or a
// store error.
func (h *Hub) OpenLog(ctx context.Context, deviceID int64, name string, tail uint32, follow bool) (*LogStream, error) {
	caps, err := h.p2.st.DeviceCapabilities(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if !capability.Has(caps, capability.LogsContainer) {
		return nil, ErrNoCapability
	}
	return h.p2.logs.open(deviceID, name, tail, follow)
}

// CloseLog must be called when the consumer stops reading the stream. It
// may be called more than once, also after the stream has ended.
func (h *Hub) CloseLog(s *LogStream) { h.p2.logs.close(s) }

// sendHub delivers one message to a connected device. It reports false when
// the device is offline or the write failed.
func (h *Hub) sendHub(deviceID int64, m *ovpv1.HubMessage) bool {
	s := h.get(deviceID)
	return s != nil && s.send(m)
}
