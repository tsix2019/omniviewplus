package ingest

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// handle processes one frame from the agent. A non-zero code asks the read
// loop to close the connection with that code and reason.
func (s *session) handle(now time.Time, m *ovpv1.AgentMessage) (code int, reason string) {
	// v0.2 frames (Snapshot, LogChunk) are rate limited by the p2 sinks themselves.
	if s.hub.handleP2(s, m) {
		return 0, ""
	}

	var kind frameKind
	switch m.GetBody().(type) {
	case *ovpv1.AgentMessage_Report:
		kind = kindReport
	case *ovpv1.AgentMessage_Hardware:
		kind = kindHardware
	case *ovpv1.AgentMessage_NetInfo:
		kind = kindNetInfo
	case *ovpv1.AgentMessage_UpgradeResult:
		s.handleUpgradeResult(m.GetUpgradeResult())
		return 0, ""
	default:
		return 0, "" // a repeated Hello or an empty frame
	}

	ok, kick := s.lim.allow(kind, now)
	if kick {
		s.hub.log.Warn("ingest: rate limit exceeded, disconnecting", "device", s.deviceID)
		return ovpv1.CloseRateLimited, "rate limit exceeded"
	}
	if !ok {
		return 0, ""
	}

	switch kind {
	case kindReport:
		s.handleReport(now, m.GetReport())
	case kindHardware:
		if h := m.GetHardware(); h != nil {
			if err := validate.Hardware(h); err != nil {
				s.hub.log.Debug("ingest: invalid hardware inventory", "device", s.deviceID, "err", err)
				break
			}
			s.saveInventory("hardware", h.GetJson())
		}
	case kindNetInfo:
		if n := m.GetNetInfo(); n != nil {
			if err := validate.NetInfo(n); err != nil {
				s.hub.log.Debug("ingest: invalid netinfo", "device", s.deviceID, "err", err)
				break
			}
			s.saveInventory("netinfo", n.GetJson())
		}
	}
	return 0, ""
}

// saveInventory stores an inventory document, waiting at most invTimeout.
// On timeout the frame is dropped. While an earlier write of this session is
// still pending the frame is dropped at once (see writeGate). The agent
// sends netinfo again on its own schedule, but hardware only after its next
// Welcome or a RefreshHardware, so a dropped hardware document stays stale
// until the agent reconnects or an operator asks for it again
// (POST /api/v1/devices/{id}/inventory/refresh).
func (s *session) saveInventory(kind string, doc []byte) {
	_, err := waitBounded(s.ctx, &s.writes, s.hub.invTimeout, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, s.hub.o.Store.SaveInventory(ctx, s.deviceID, kind, doc)
	})
	switch {
	case err == nil:
	case errors.Is(err, errWritePending):
		s.hub.log.Debug("ingest: earlier store write still pending, inventory frame dropped", "device", s.deviceID, "kind", kind)
	case errors.Is(err, context.DeadlineExceeded):
		s.hub.log.Warn("ingest: inventory write timed out, frame dropped", "device", s.deviceID, "kind", kind)
	case errors.Is(err, context.Canceled), errors.Is(err, store.ErrNotFound):
		// The connection is closing, or the device was deleted while this
		// frame was in flight.
		s.hub.log.Debug("ingest: cannot save inventory", "device", s.deviceID, "kind", kind, "err", err)
	default:
		s.hub.log.Error("ingest: cannot save inventory", "device", s.deviceID, "kind", kind, "err", err)
	}
}

// errWritePending: an earlier bounded write of the same session has not
// returned yet, so the frame was dropped without waiting.
var errWritePending = errors.New("ingest: an earlier store write is still pending")

// writeGate lets one bounded store write of a session be in flight. Each
// write may hold the read loop for the full timeout, and a connecting agent
// sends hardware, netinfo and up to four snapshots back to back: waiting
// for each in turn while the store is stuck (a VACUUM INTO) would keep the
// read loop from the pongs past ovpv1.PingTimeout. With the gate only the
// first frame waits; the others are dropped at once until the abandoned
// write returns. Snapshots and netinfo come again on the agent's schedule;
// hardware does not (see saveInventory).
type writeGate struct{ busy atomic.Bool }

// waitBounded runs fn in its own goroutine and waits at most d for it,
// returning ctx.Err() of the bounded context on timeout. fn hands its
// result back only through its return values: on a timeout it keeps
// running after waitBounded returned, so it must not write variables of the
// caller. Once the store has queued a write it waits for the writer
// goroutine regardless of ctx, and the writer may be busy for minutes with a
// VACUUM INTO, while the read loop that calls this must keep reading (pongs
// included). An abandoned write finds ctx done when the writer reaches it
// and is not applied unless it was already committing.
//
// gate, when not nil, is held from the start of fn until fn returns, even
// after waitBounded gave up on it; while it is held, waitBounded returns
// errWritePending at once.
func waitBounded[T any](parent context.Context, gate *writeGate, d time.Duration, fn func(ctx context.Context) (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	if gate != nil && !gate.busy.CompareAndSwap(false, true) {
		var zero T
		return zero, errWritePending
	}
	ctx, cancel := context.WithTimeout(parent, d)
	defer cancel()
	res := make(chan result, 1) // buffered: an abandoned fn never blocks
	go func() {
		v, err := fn(ctx)
		if gate != nil {
			gate.busy.Store(false) // before the result, so the next frame finds it free
		}
		res <- result{v, err}
	}()
	select {
	case r := <-res:
		return r.v, r.err
	case <-ctx.Done():
		select {
		case r := <-res: // finished at the same moment
			return r.v, r.err
		default:
			var zero T
			return zero, ctx.Err()
		}
	}
}

func (s *session) handleReport(now time.Time, r *ovpv1.Report) {
	if r == nil {
		return
	}
	h := s.hub
	recvMS := now.UnixMilli()
	// The device is alive even if this report turns out to be unusable.
	h.o.Store.TouchDevice(s.deviceID, recvMS)

	if err := validate.Report(r); err != nil {
		h.log.Debug("ingest: invalid report", "device", s.deviceID, "err", err)
		return
	}
	// Labels (sensor, GPU, container and pool names) are shown in the
	// panel: they lose the bidi controls as well (decision D2).
	for _, sm := range r.GetSamples() {
		sm.Label = display.StripBidi(sm.Label)
	}
	age := r.GetAgeMs()
	if age > maxAgeMS {
		return
	}
	ts := recvMS - int64(age)

	samples := r.GetSamples()
	if len(samples) > 0 {
		points := make([]store.SamplePoint, len(samples))
		for i, sm := range samples {
			points[i] = store.SamplePoint{
				DeviceID: s.deviceID, Metric: sm.GetMetric(), Label: sm.GetLabel(), TS: ts, Value: sm.GetValue(),
			}
		}
		h.o.Store.AppendSamples(points)
	}

	var results []*ovpv1.ProbeResult
	for _, pr := range r.GetProbeResults() {
		if s.knownProbe(pr.GetProbeId()) {
			// A failure reason can quote the probed service (an error
			// message, a certificate name): drop bidi controls as for
			// every other agent-supplied text shown in the UI.
			pr.Detail = display.Clean(pr.GetDetail(), maxProbeDetail)
			results = append(results, pr)
		}
	}
	if len(results) > 0 {
		// Rewrite the agent's timestamps to hub time first, so the stored
		// rows and the callbacks agree. Normalizing is idempotent, so the
		// store computes the same values again.
		store.NormalizeProbeTimes(results, recvMS, age)
		h.o.Store.AppendProbeResults(s.deviceID, results, recvMS, age)
		if h.o.OnProbe != nil {
			for _, pr := range results {
				h.o.OnProbe(s.deviceID, pr)
			}
		}
	}

	if h.o.OnReport != nil {
		h.o.OnReport(s.deviceID, ts, samples)
	}
}

func (s *session) handleUpgradeResult(r *ovpv1.UpgradeResult) {
	if r == nil {
		return
	}
	r.Version = display.Clean(r.GetVersion(), 64)
	r.Error = display.Clean(r.GetError(), 256)
	s.hub.mu.Lock()
	fn := s.hub.onUpgrade
	s.hub.mu.Unlock()
	if fn != nil {
		fn(s.deviceID, r)
	}
}
