package ingest

import (
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// handle processes one frame from the agent. A non-zero code asks the read
// loop to close the connection with that code and reason.
func (s *session) handle(now time.Time, m *ovpv1.AgentMessage) (code int, reason string) {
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

func (s *session) saveInventory(kind string, doc []byte) {
	if err := s.hub.o.Store.SaveInventory(s.ctx, s.deviceID, kind, doc); err != nil {
		s.hub.log.Error("ingest: cannot save inventory", "device", s.deviceID, "kind", kind, "err", err)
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
	r.Version = validate.CleanString(r.GetVersion(), 64)
	r.Error = validate.CleanString(r.GetError(), 256)
	s.hub.mu.Lock()
	fn := s.hub.onUpgrade
	s.hub.mu.Unlock()
	if fn != nil {
		fn(s.deviceID, r)
	}
}
