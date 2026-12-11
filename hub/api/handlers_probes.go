package api

import (
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

func init() { registrars = append(registrars, (*Server).registerProbeRoutes) }

// registerProbeRoutes registers the two phase-1 probe routes that serve
// every probe kind unchanged; the others live in probes_p2.go.
func (s *Server) registerProbeRoutes() {
	s.Handle("DELETE /api/v1/probes/{id}", auth.RoleOperator, s.handleDeleteProbe)
	s.Handle("GET /api/v1/probes/{id}/history", auth.RoleViewer, s.handleProbeHistory)
}

func probeTarget(id int64) string { return "probe:" + strconv.FormatInt(id, 10) }

func (s *Server) handleDeleteProbe(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	existing, err := s.d.Store.GetProbe(r.Context(), id)
	if err != nil {
		return err
	}
	if err := s.d.Store.DeleteProbe(r.Context(), id); err != nil {
		return err
	}
	if existing.DeviceID != 0 { // hub-run probes have no agent to notify
		s.ing.PushConfig(existing.DeviceID)
	}
	s.Audit(r, "probe.delete", probeTarget(id), map[string]any{"device_id": existing.DeviceID, "name": existing.Name})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type probePointJSON struct {
	TS        int64   `json:"ts"`
	OKCount   int     `json:"ok_count"`
	Total     int     `json:"total"`
	LatencyMS float64 `json:"latency_ms"`
	Detail    string  `json:"detail"`
}

type probeHistoryJSON struct {
	ProbeID    int64            `json:"probe_id"`
	From       int64            `json:"from"`
	To         int64            `json:"to"`
	Resolution string           `json:"resolution"`
	Points     []probePointJSON `json:"points"`
}

func (s *Server) handleProbeHistory(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if _, err := s.d.Store.GetProbe(r.Context(), id); err != nil {
		return err
	}
	from, to, err := rangeParams(r, s.d.Clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	points, resolution, err := s.d.Store.ProbeHistory(r.Context(), id, from, to)
	if err != nil {
		return err
	}
	out := probeHistoryJSON{ProbeID: id, From: from, To: to, Resolution: resolution, Points: make([]probePointJSON, 0, len(points))}
	for _, p := range points {
		out.Points = append(out.Points, probePointJSON{TS: p.TS, OKCount: p.OKCount, Total: p.Total, LatencyMS: p.LatencyMS, Detail: p.Detail})
	}
	WriteJSON(w, http.StatusOK, out)
	return nil
}
