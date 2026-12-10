package api

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func init() { registrars = append(registrars, (*Server).registerProbeRoutes) }

func (s *Server) registerProbeRoutes() {
	s.Handle("GET /api/v1/devices/{id}/probes", auth.RoleViewer, s.handleListProbes)
	s.Handle("POST /api/v1/devices/{id}/probes", auth.RoleOperator, s.handleCreateProbe)
	s.Handle("PUT /api/v1/probes/{id}", auth.RoleOperator, s.handleUpdateProbe)
	s.Handle("DELETE /api/v1/probes/{id}", auth.RoleOperator, s.handleDeleteProbe)
	s.Handle("GET /api/v1/probes/{id}/history", auth.RoleViewer, s.handleProbeHistory)
}

// probeJSON is the Probe schema.
type probeJSON struct {
	ID            int64  `json:"id"`
	DeviceID      int64  `json:"device_id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Target        string `json:"target"`
	IntervalSec   int    `json:"interval_sec"`
	TimeoutSec    int    `json:"timeout_sec"`
	Expect        string `json:"expect"`
	ExpectStatus  int    `json:"expect_status"`
	Severity      string `json:"severity"`
	Enabled       bool   `json:"enabled"`
	LastOK        *bool  `json:"last_ok"`
	LastCheckedAt int64  `json:"last_checked_at"`
}

func toProbeJSON(p *store.Probe) probeJSON {
	return probeJSON{
		ID: p.ID, DeviceID: p.DeviceID, Name: p.Name, Kind: p.Kind, Target: p.Target,
		IntervalSec: p.IntervalSec, TimeoutSec: p.TimeoutSec, Expect: p.Expect, ExpectStatus: p.ExpectStatus,
		Severity: p.Severity, Enabled: p.Enabled, LastOK: p.LastOK, LastCheckedAt: p.LastCheckedAt,
	}
}

// probeInput is the ProbeInput schema; pointers tell "absent" from zero.
type probeInput struct {
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	Target       string  `json:"target"`
	IntervalSec  *int    `json:"interval_sec"`
	TimeoutSec   *int    `json:"timeout_sec"`
	Expect       string  `json:"expect"`
	ExpectStatus *int    `json:"expect_status"`
	Severity     *string `json:"severity"`
	Enabled      *bool   `json:"enabled"`
}

// toProbe validates the input and applies the defaults (60 s interval,
// 10 s timeout, severity warning, enabled).
func (in *probeInput) toProbe() (store.Probe, error) {
	p := store.Probe{Kind: in.Kind, IntervalSec: 60, TimeoutSec: 10, Severity: "warning", Enabled: true}
	var err error
	if p.Name, err = cleanText("name", in.Name, 1, maxNameLen); err != nil {
		return p, err
	}
	if p.Target, err = cleanText("target", in.Target, 1, 512); err != nil {
		return p, err
	}
	if p.Expect, err = cleanText("expect", in.Expect, 0, 256); err != nil {
		return p, err
	}
	if in.IntervalSec != nil {
		p.IntervalSec = *in.IntervalSec
	}
	if in.TimeoutSec != nil {
		p.TimeoutSec = *in.TimeoutSec
	}
	if in.ExpectStatus != nil {
		p.ExpectStatus = *in.ExpectStatus
	}
	if in.Severity != nil {
		p.Severity = *in.Severity
	}
	if in.Enabled != nil {
		p.Enabled = *in.Enabled
	}

	switch {
	case p.IntervalSec < validate.MinProbeIntervalSec || p.IntervalSec > validate.MaxProbeIntervalSec:
		return p, badRequest(fmt.Sprintf("interval_sec must be between %d and %d", validate.MinProbeIntervalSec, validate.MaxProbeIntervalSec))
	case p.TimeoutSec < validate.MinProbeTimeoutSec || p.TimeoutSec > validate.MaxProbeTimeoutSec:
		return p, badRequest(fmt.Sprintf("timeout_sec must be between %d and %d", validate.MinProbeTimeoutSec, validate.MaxProbeTimeoutSec))
	case p.Severity != "info" && p.Severity != "warning" && p.Severity != "critical":
		return p, badRequest(`severity must be "info", "warning" or "critical"`)
	case p.ExpectStatus != 0 && (p.ExpectStatus < 100 || p.ExpectStatus > 599):
		return p, badRequest("expect_status must be 0 or an HTTP status code")
	}
	switch p.Kind {
	case "http":
		u, err := url.Parse(p.Target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return p, badRequest("target must be an http:// or https:// URL")
		}
		if u.User != nil {
			return p, badRequest("target must not contain credentials")
		}
	case "tcp":
		host, port, err := net.SplitHostPort(p.Target)
		n, perr := strconv.Atoi(port)
		if err != nil || host == "" || perr != nil || n < 1 || n > 65535 {
			return p, badRequest("target must be host:port")
		}
	case "process":
		if strings.ContainsAny(p.Target, `/\`) {
			return p, badRequest("target must be a process name without a path")
		}
	default:
		return p, badRequest(`kind must be "http", "tcp" or "process"`)
	}
	if p.Kind != "http" && (p.Expect != "" || p.ExpectStatus != 0) {
		return p, badRequest("expect and expect_status apply to http probes only")
	}
	// Final check with the same validator the agent protocol uses.
	spec := &ovpv1.ProbeSpec{
		Kind: p.Kind, Target: p.Target, IntervalSec: uint32(p.IntervalSec), TimeoutSec: uint32(p.TimeoutSec),
		Expect: p.Expect, ExpectStatus: uint32(p.ExpectStatus),
	}
	if err := validate.ProbeSpec(spec); err != nil {
		return p, badRequest("invalid probe: " + err.Error())
	}
	return p, nil
}

func probeTarget(id int64) string { return "probe:" + strconv.FormatInt(id, 10) }

func (s *Server) handleListProbes(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	probes, err := s.d.Store.ListProbes(r.Context(), d.ID)
	if err != nil {
		return err
	}
	items := make([]probeJSON, 0, len(probes))
	for i := range probes {
		items = append(items, toProbeJSON(&probes[i]))
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

func (s *Server) handleCreateProbe(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	var in probeInput
	if err := DecodeJSON(r, &in); err != nil {
		return err
	}
	p, err := in.toProbe()
	if err != nil {
		return err
	}
	p.DeviceID = d.ID
	id, err := s.d.Store.CreateProbe(r.Context(), p, s.d.Clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	s.ing.PushConfig(d.ID)
	s.Audit(r, "probe.create", probeTarget(id), map[string]any{"device_id": d.ID, "name": p.Name, "kind": p.Kind, "target": p.Target})
	created, err := s.d.Store.GetProbe(r.Context(), id)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusCreated, toProbeJSON(created))
	return nil
}

func (s *Server) handleUpdateProbe(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	existing, err := s.d.Store.GetProbe(r.Context(), id)
	if err != nil {
		return err
	}
	var in probeInput
	if err := DecodeJSON(r, &in); err != nil {
		return err
	}
	p, err := in.toProbe()
	if err != nil {
		return err
	}
	p.ID = id
	if err := s.d.Store.UpdateProbe(r.Context(), p); err != nil {
		return err
	}
	s.ing.PushConfig(existing.DeviceID)
	s.Audit(r, "probe.update", probeTarget(id), map[string]any{"device_id": existing.DeviceID, "name": p.Name, "kind": p.Kind, "target": p.Target, "enabled": p.Enabled})
	updated, err := s.d.Store.GetProbe(r.Context(), id)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, toProbeJSON(updated))
	return nil
}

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
	s.ing.PushConfig(existing.DeviceID)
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
