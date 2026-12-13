package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/display"
)

const (
	summaryTTL             = 10 * time.Second
	summaryMaxBytes        = 4096
	summaryMaxDevices      = 4
	summaryTitleRunes      = 80
	summaryShortTitleRunes = 20
	// summaryMaxCacheEntries bounds the cache: one entry per device list
	// asked for in the last 10 seconds.
	summaryMaxCacheEntries = 256
)

func init() { routeSets = append(routeSets, (*Service).registerSummaryRoutes) }

// The summary accepts the widget token, which the generic authentication
// rejects, so it is registered as public and authenticates by itself.
func (s *Service) registerSummaryRoutes(srv *api.Server) {
	srv.HandlePublic("GET /api/v1/mobile/summary", s.public(s.handleSummary))
}

type summaryCounts struct {
	Online     int `json:"online"`
	Offline    int `json:"offline"`
	Firing     int `json:"firing"`
	ProbesDown int `json:"probes_down"`
}

type summaryDevice struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Online  bool     `json:"online"`
	Status  string   `json:"status"`
	CPU     *float64 `json:"cpu"`
	Mem     *float64 `json:"mem"`
	DiskMax *float64 `json:"disk_max"`
}

type summaryAlert struct {
	ID       int64  `json:"id"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	FiredAt  int64  `json:"fired_at"`
}

type summaryJSON struct {
	At       int64           `json:"at"`
	HubName  string          `json:"hub_name"`
	Counts   summaryCounts   `json:"counts"`
	Devices  []summaryDevice `json:"devices"`
	TopAlert *summaryAlert   `json:"top_alert"`
}

// handleSummary serves the widget summary. The caller is authenticated on
// every request, before the cache is consulted, so a revoked phone never
// gets a cached body.
func (s *Service) handleSummary(w http.ResponseWriter, r *http.Request) error {
	a, _, err := s.auth.AuthenticateMobile(r.Context(), auth.BearerToken(r))
	if errors.Is(err, auth.ErrUnauthenticated) {
		return api.Error(http.StatusUnauthorized, "unauthorized", "send the phone or widget token of a paired phone")
	}
	if err != nil {
		return err
	}
	if a.User.MustChangePassword {
		return errPasswordChange()
	}
	ids, err := parseDeviceIDs(r.URL.Query().Get("devices"))
	if err != nil {
		return err
	}
	body, err := s.summaryBody(r.Context(), ids)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, max-age=10")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	return nil
}

// parseDeviceIDs reads ?devices=: at most 4 comma-separated ids, each by
// the one rule for ids (api.ParseID). Repeated ids count once; the order is
// kept.
func parseDeviceIDs(raw string) ([]int64, error) {
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	if len(parts) > summaryMaxDevices {
		return nil, badRequest("devices takes at most 4 ids")
	}
	var ids []int64
	seen := map[int64]bool{}
	for _, p := range parts {
		id, ok := api.ParseID(p)
		if !ok {
			return nil, badRequest("devices must be comma-separated device ids, e.g. 1,2")
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func cacheKey(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}

// summaryBody returns the encoded summary for the device list, from the
// cache when it is younger than summaryTTL. The summary does not depend on
// the caller: every user sees the same devices and alerts.
func (s *Service) summaryBody(ctx context.Context, ids []int64) ([]byte, error) {
	key := cacheKey(ids)
	now := s.clk.Now()
	s.cacheMu.Lock()
	if c, ok := s.cache[key]; ok && now.Sub(c.built) < summaryTTL {
		s.cacheMu.Unlock()
		return c.body, nil
	}
	s.cacheMu.Unlock()

	sum, err := s.buildSummary(ctx, ids, now)
	if err != nil {
		return nil, err
	}
	body, err := encodeSummary(sum)
	if err != nil {
		return nil, err
	}
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	for k, c := range s.cache {
		if now.Sub(c.built) >= summaryTTL {
			delete(s.cache, k)
		}
	}
	if len(s.cache) < summaryMaxCacheEntries {
		s.cache[key] = cachedSummary{built: now, body: body}
	}
	return body, nil
}

func (s *Service) isOnline(id int64) bool { return s.online != nil && s.online.Online(id) }

func (s *Service) buildSummary(ctx context.Context, ids []int64, now time.Time) (summaryJSON, error) {
	out := summaryJSON{At: now.UnixMilli(), HubName: s.hubName(), Devices: []summaryDevice{}}
	devs, err := s.st.ListDevices(ctx)
	if err != nil {
		return out, err
	}
	// Counted by the overview's rules: a device that never connected is
	// neither online nor offline.
	status := make(map[int64]string, len(devs))
	names := make(map[int64]string, len(devs))
	for i := range devs {
		d := &devs[i]
		names[d.ID] = d.Name
		status[d.ID] = api.DeviceStatus(d, s.isOnline(d.ID))
		switch status[d.ID] {
		case "online":
			out.Counts.Online++
		case "offline":
			out.Counts.Offline++
		}
	}
	for _, id := range ids {
		name, ok := names[id]
		if !ok {
			continue
		}
		// status is the overview's three-way value (online, offline,
		// never); online stays for apps that only read the boolean.
		d := summaryDevice{ID: id, Name: display.Clean(name, maxNameRunes), Online: status[id] == "online", Status: status[id]}
		if d.Online {
			cpu, mem, diskMax := api.DeviceLoad(s.st, id)
			d.CPU, d.Mem, d.DiskMax = round1(cpu), round1(mem), round1(diskMax)
		}
		out.Devices = append(out.Devices, d)
	}
	firing, top, err := s.st.MobileAlertSummary(ctx)
	if err != nil {
		return out, err
	}
	out.Counts.Firing = firing
	if top != nil {
		out.TopAlert = &summaryAlert{ID: top.ID, Severity: top.Severity,
			Title: display.Clean(top.Title, summaryTitleRunes), FiredAt: top.FiredAt}
	}
	if out.Counts.ProbesDown, err = s.st.CountFailingProbes(ctx); err != nil {
		return out, err
	}
	return out, nil
}

func round1(v *float64) *float64 {
	if v == nil {
		return nil
	}
	r := math.Round(*v*10) / 10
	return &r
}

// encodeSummary marshals the summary and keeps it within summaryMaxBytes:
// it drops devices from the end, then shortens the alert title. With the
// name and title limits above neither should ever be needed; if even that
// is not enough the body is sent as it is.
func encodeSummary(sum summaryJSON) ([]byte, error) {
	for {
		body, err := json.Marshal(sum)
		if err != nil || len(body) <= summaryMaxBytes {
			return body, err
		}
		switch {
		case len(sum.Devices) > 0:
			sum.Devices = sum.Devices[:len(sum.Devices)-1]
		case sum.TopAlert != nil:
			short := *sum.TopAlert
			short.Title = display.Clean(short.Title, summaryShortTitleRunes)
			if short.Title == sum.TopAlert.Title {
				return body, nil
			}
			sum.TopAlert = &short
		default:
			return body, nil
		}
	}
}
