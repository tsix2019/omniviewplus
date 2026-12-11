package statuspage

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	StatusUp       = "up"
	StatusDown     = "down"
	StatusDegraded = "degraded"
	StatusUnknown  = "unknown"
)

const (
	maxPublicIncidents = 20
	// A device silent for longer than this, whose agent is not connected,
	// is shown as down even when no offline alert exists (for example when
	// the offline rule is disabled).
	staleAfterMS = int64(5 * 60_000)
)

// errNotPublished is returned for a page that must not be shown publicly:
// a draft, or (in the public handlers) an unknown slug.
var errNotPublished = errors.New("statuspage: page is not published")

// PublicView is the only shape a public status response is built from.
// It must never gain a field that identifies a device or probe (id,
// host name, address, target) or carries a metric value.
type PublicView struct {
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Theme       string           `json:"theme"`
	Overall     string           `json:"overall"`
	Items       []PublicItem     `json:"items"`
	Incidents   []PublicIncident `json:"incidents"`
	GeneratedAt int64            `json:"generated_at"`
}

type PublicItem struct {
	Name      string     `json:"name"`
	Type      string     `json:"type"`
	Status    string     `json:"status"`
	Uptime24h *float64   `json:"uptime_24h"`
	Uptime7d  *float64   `json:"uptime_7d"`
	Uptime30d *float64   `json:"uptime_30d"`
	History   []*float64 `json:"history"` // 30 entries for devices and probes, empty for headings
}

type PublicIncident struct {
	Title     string `json:"title"`
	Status    string `json:"status"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

// viewSource is the data a public view is built from. *store.Store
// satisfies it.
type viewSource interface {
	StatusDeviceState(ctx context.Context, deviceID int64) (*store.StatusDeviceState, error)
	StatusProbeState(ctx context.Context, probeID int64) (*store.StatusProbeState, error)
	OfflineIntervals(ctx context.Context, deviceID, fromMS, toMS int64) ([]store.DownInterval, error)
	ProbeHourly(ctx context.Context, probeID, fromMS, toMS int64) ([]store.ProbeHour, error)
	ListStatusIncidents(ctx context.Context, pageID, beforeID int64, limit int) ([]store.StatusIncident, error)
}

var _ viewSource = (*store.Store)(nil)

// buildView builds the public view of a published page; a draft gives
// errNotPublished. online reports whether a device's agent is connected
// (ingest.Hub.Online); nil decides on last_seen alone.
//
// Every text is cleaned again (D2) although the management routes store
// it clean, so that rows written by any other path cannot reach the
// public surface with bidi or control characters.
func buildView(ctx context.Context, src viewSource, page *store.StatusPage, now time.Time, online func(int64) bool) (*PublicView, error) {
	if !page.Published {
		return nil, errNotPublished
	}
	items, err := decodeItems(page)
	if err != nil {
		return nil, err
	}
	nowMS := now.UnixMilli()
	v := &PublicView{
		Title:       cleanLine(page.Title, maxTitle),
		Description: cleanText(page.Description, maxDescription),
		Theme:       publicTheme(page.Theme),
		Items:       make([]PublicItem, 0, len(items)),
		Incidents:   []PublicIncident{},
		GeneratedAt: nowMS,
	}
	for _, it := range items {
		pi := PublicItem{Name: cleanLine(it.Name, maxItemName), Type: it.Type, Status: StatusUnknown, History: []*float64{}}
		var err error
		switch it.Type {
		case ItemDevice:
			pi.History = make([]*float64, historyDays)
			err = fillDevice(ctx, src, &pi, it.ID, nowMS, online)
		case ItemProbe:
			pi.History = make([]*float64, historyDays)
			err = fillProbe(ctx, src, &pi, it.ID, nowMS)
		case ItemHeading:
		default:
			continue // never stored by the management routes; not in the public schema
		}
		if err != nil {
			return nil, err
		}
		v.Items = append(v.Items, pi)
	}
	v.Overall = overall(v.Items)

	incidents, err := src.ListStatusIncidents(ctx, page.ID, 0, maxPublicIncidents)
	if err != nil {
		return nil, err
	}
	for _, in := range incidents {
		v.Incidents = append(v.Incidents, PublicIncident{
			Title: cleanLine(in.Title, maxIncidentTitle), Status: in.Status, Body: cleanText(in.Body, maxIncidentBody),
			CreatedAt: in.CreatedAt, UpdatedAt: in.UpdatedAt,
		})
	}
	return v, nil
}

// publicTheme returns theme if it is one of the schema's values, else
// "auto".
func publicTheme(theme string) string {
	if slices.Contains(themes, theme) {
		return theme
	}
	return "auto"
}

// dayWindow returns the i-th of the last historyDays UTC days, oldest
// first; the last one ends now.
func dayWindow(i int, nowMS int64) (from, to int64) {
	from = floorDay(nowMS) - int64(historyDays-1-i)*dayMS
	return from, min(from+dayMS, nowMS)
}

func fillDevice(ctx context.Context, src viewSource, pi *PublicItem, id, nowMS int64, online func(int64) bool) error {
	st, err := src.StatusDeviceState(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil // deleted after the page was configured: stays unknown
	}
	if err != nil {
		return err
	}
	pi.Status = deviceStatus(st, nowMS, online)
	if st.LastSeen == 0 {
		return nil
	}
	down, err := src.OfflineIntervals(ctx, id, nowMS-30*dayMS, nowMS)
	if err != nil {
		return err
	}
	pi.Uptime24h = deviceUptime(down, st.CreatedAt, nowMS-dayMS, nowMS)
	pi.Uptime7d = deviceUptime(down, st.CreatedAt, nowMS-7*dayMS, nowMS)
	pi.Uptime30d = deviceUptime(down, st.CreatedAt, nowMS-30*dayMS, nowMS)
	for i := range pi.History {
		from, to := dayWindow(i, nowMS)
		pi.History[i] = deviceUptime(down, st.CreatedAt, from, to)
	}
	return nil
}

func fillProbe(ctx context.Context, src viewSource, pi *PublicItem, id, nowMS int64) error {
	st, err := src.StatusProbeState(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	pi.Status = probeStatus(st)
	hours, err := src.ProbeHourly(ctx, id, floorHour(nowMS-30*dayMS), nowMS)
	if err != nil {
		return err
	}
	pi.Uptime24h = probeUptime(hours, floorHour(nowMS-dayMS), nowMS)
	pi.Uptime7d = probeUptime(hours, floorHour(nowMS-7*dayMS), nowMS)
	pi.Uptime30d = probeUptime(hours, floorHour(nowMS-30*dayMS), nowMS)
	for i := range pi.History {
		from, _ := dayWindow(i, nowMS)
		pi.History[i] = probeUptime(hours, from, from+dayMS)
	}
	return nil
}

// deviceStatus: unknown before the first report; down while the offline
// alert fires, or when the agent is not connected and has been silent for
// more than five minutes; up otherwise. A connected agent may report only
// every 300 s, so last_seen alone would flap (A12-2, as attention A7-2).
func deviceStatus(st *store.StatusDeviceState, nowMS int64, online func(int64) bool) string {
	switch {
	case st.LastSeen == 0:
		return StatusUnknown
	case st.OfflineFiring:
		return StatusDown
	case online != nil && online(st.ID):
		return StatusUp
	case nowMS-st.LastSeen > staleAfterMS:
		return StatusDown
	default:
		return StatusUp
	}
}

func probeStatus(st *store.StatusProbeState) string {
	switch {
	case !st.Enabled || st.LastOK == nil:
		return StatusUnknown
	case *st.LastOK:
		return StatusUp
	case st.AlertFiring:
		return StatusDown
	default:
		return StatusDegraded
	}
}

// overall summarises the items with a known status.
func overall(items []PublicItem) string {
	var known, down, degraded int
	for _, it := range items {
		switch it.Status {
		case StatusUp:
			known++
		case StatusDown:
			known++
			down++
		case StatusDegraded:
			known++
			degraded++
		}
	}
	switch {
	case known == 0:
		return StatusUnknown
	case down == known:
		return StatusDown
	case down+degraded > 0:
		return StatusDegraded
	default:
		return StatusUp
	}
}
