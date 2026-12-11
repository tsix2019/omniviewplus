package traffic

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/tzname"
)

const (
	// maxIfaceLen and maxPriceLen are the byte limits of the two free-text
	// plan fields, after cleaning (openapi maxLength).
	maxIfaceLen = 128
	maxPriceLen = 64
	// maxRawTextLen caps a free-text field before cleaning. Within it,
	// display.Clean never reaches its rune cap, so cleaning cannot cut off
	// the real text behind a long run of control or bidi characters (an
	// iface cut down to "" would mean "all interfaces").
	maxRawTextLen = 1024
	// maxInputBytes caps quota_bytes and used_bytes at 2^53, so that the
	// float math of SplitCalibration and the quota percentage stays exact
	// and cannot overflow.
	maxInputBytes = 1 << 53
	defaultLimit  = 50
	maxLimit      = 200
)

type planJSON struct {
	Iface      string `json:"iface"`
	CycleKind  string `json:"cycle_kind"`
	CycleDay   int    `json:"cycle_day"`
	CycleDays  int    `json:"cycle_days"`
	AnchorAt   int64  `json:"anchor_at"`
	TZ         string `json:"tz"`
	QuotaBytes int64  `json:"quota_bytes"`
	Direction  string `json:"direction"`
	ExpiresAt  *int64 `json:"expires_at,omitempty"`
	Price      string `json:"price"`
	UpdatedAt  int64  `json:"updated_at"`
}

type cycleJSON struct {
	CycleStart int64  `json:"cycle_start"`
	CycleEnd   *int64 `json:"cycle_end,omitempty"`
	RXBytes    int64  `json:"rx_bytes"`
	TXBytes    int64  `json:"tx_bytes"`
	AdjRXBytes int64  `json:"adj_rx_bytes"`
	AdjTXBytes int64  `json:"adj_tx_bytes"`
	UsedBytes  int64  `json:"used_bytes"`
}

type usageJSON struct {
	cycleJSON
	QuotaPct *float64 `json:"quota_pct,omitempty"`
	DaysLeft *float64 `json:"days_left,omitempty"`
}

type statusJSON struct {
	Configured bool       `json:"configured"`
	Plan       *planJSON  `json:"plan,omitempty"`
	Usage      *usageJSON `json:"usage,omitempty"`
}

type historyJSON struct {
	Items      []cycleJSON `json:"items"`
	NextCursor *string     `json:"next_cursor"` // null on the last page
}

// planInput is the PUT body. Zero values mean "use the default".
type planInput struct {
	Iface      string `json:"iface"`
	CycleKind  string `json:"cycle_kind"`
	CycleDay   int    `json:"cycle_day"`
	CycleDays  int    `json:"cycle_days"`
	AnchorAt   int64  `json:"anchor_at"`
	TZ         string `json:"tz"`
	QuotaBytes int64  `json:"quota_bytes"`
	Direction  string `json:"direction"`
	ExpiresAt  *int64 `json:"expires_at"`
	Price      string `json:"price"`
}

type calibrateInput struct {
	UsedBytes *int64 `json:"used_bytes"`
}

func toCycleJSON(direction string, u *store.TrafficUsage, end *int64) cycleJSON {
	return cycleJSON{
		CycleStart: u.CycleStart, CycleEnd: end,
		RXBytes: u.RX, TXBytes: u.TX, AdjRXBytes: u.AdjRX, AdjTXBytes: u.AdjTX,
		UsedBytes: Used(direction, u),
	}
}

func toStatusJSON(s *Status) statusJSON {
	p := s.Plan
	return statusJSON{
		Configured: true,
		Plan: &planJSON{
			Iface: p.Iface, CycleKind: p.CycleKind, CycleDay: p.CycleDay, CycleDays: p.CycleDays,
			AnchorAt: p.AnchorAt, TZ: p.TZ, QuotaBytes: p.QuotaBytes, Direction: p.Direction,
			ExpiresAt: p.ExpiresAt, Price: p.Price, UpdatedAt: p.UpdatedAt,
		},
		Usage: &usageJSON{
			cycleJSON: toCycleJSON(p.Direction, &s.Usage, s.CycleEnd),
			QuotaPct:  s.QuotaPct,
			DaysLeft:  s.DaysLeft,
		},
	}
}

// cleanText is a free-text plan field as stored and shown (decision D2):
// without control or bidi characters, trimmed, at most max bytes. Raw input
// above maxRawTextLen bytes is refused before cleaning, so the rune cap of
// display.Clean never truncates.
func cleanText(field, s string, max int) (string, error) {
	if len(s) > maxRawTextLen {
		return "", fmt.Errorf("%s must be at most %d bytes long", field, max)
	}
	s = strings.TrimSpace(display.Clean(s, maxRawTextLen))
	if len(s) > max {
		return "", fmt.Errorf("%s must be at most %d bytes long", field, max)
	}
	return s, nil
}

// normalizePlan applies defaults and validates a PUT body. anchor_at 0 is
// left for SetPlan, which resolves it against the stored plan inside its
// transaction and refuses a negative or future anchor.
func normalizePlan(in planInput, deviceID, nowMS int64) (store.TrafficPlan, error) {
	p := store.TrafficPlan{
		DeviceID: deviceID, CycleKind: in.CycleKind, CycleDay: in.CycleDay, CycleDays: in.CycleDays,
		AnchorAt: in.AnchorAt, TZ: in.TZ, QuotaBytes: in.QuotaBytes, Direction: in.Direction,
		ExpiresAt: in.ExpiresAt, UpdatedAt: nowMS,
	}
	var err error
	if p.Iface, err = cleanText("iface", in.Iface, maxIfaceLen); err != nil {
		return p, err
	}
	if p.Price, err = cleanText("price", in.Price, maxPriceLen); err != nil {
		return p, err
	}
	switch p.CycleKind {
	case "monthly", "days", "manual":
	default:
		return p, errors.New("cycle_kind must be monthly, days or manual")
	}
	if p.CycleDay == 0 {
		p.CycleDay = 1
	}
	if p.CycleDay < 1 || p.CycleDay > 31 {
		return p, errors.New("cycle_day must be between 1 and 31")
	}
	if p.CycleDays == 0 {
		p.CycleDays = 30
	}
	if p.CycleDays < 1 || p.CycleDays > 366 {
		return p, errors.New("cycle_days must be between 1 and 366")
	}
	if p.TZ == "" {
		p.TZ = "UTC"
	}
	// The same check as recurring silences: a canonical name of the embedded
	// zone database, not "Local" and not a path variant a host may resolve.
	if !tzname.Valid(p.TZ) {
		return p, errors.New("tz must be an IANA time zone name")
	}
	if p.QuotaBytes < 0 || p.QuotaBytes > maxInputBytes {
		return p, errors.New("quota_bytes must be between 0 and 2^53")
	}
	switch p.Direction {
	case "":
		p.Direction = "both"
	case "both", "rx", "tx", "max":
	default:
		return p, errors.New("direction must be both, rx, tx or max")
	}
	if p.ExpiresAt != nil && *p.ExpiresAt <= 0 {
		return p, errors.New("expires_at must be a positive Unix millisecond timestamp")
	}
	return p, nil
}

func badRequest(msg string) error {
	return api.Error(http.StatusBadRequest, "bad_request", msg)
}

func notFound(msg string) error {
	return api.Error(http.StatusNotFound, "not_found", msg)
}

// RegisterRoutes registers the traffic ledger routes (phase-2 spec 7.1 / 9.1):
// reads for viewers, changes for operators, each change audited.
func (l *Ledger) RegisterRoutes(s *api.Server) {
	audit := func(r *http.Request, action string, deviceID int64, detail any) {
		s.Audit(r, action, "device:"+strconv.FormatInt(deviceID, 10), detail)
	}

	s.Handle("GET /api/v1/devices/{id}/traffic", auth.RoleViewer, func(w http.ResponseWriter, r *http.Request) error {
		id, err := l.pathDevice(r)
		if err != nil {
			return err
		}
		return l.writeStatus(w, r, id)
	})

	s.Handle("PUT /api/v1/devices/{id}/traffic", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		id, err := l.pathDevice(r)
		if err != nil {
			return err
		}
		var in planInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		p, err := normalizePlan(in, id, l.clk.Now().UnixMilli())
		if err != nil {
			return badRequest(err.Error())
		}
		if err := l.SetPlan(r.Context(), p); err != nil {
			if errors.Is(err, ErrInvalidAnchor) {
				return badRequest("anchor_at must not be negative or in the future")
			}
			return err
		}
		audit(r, "traffic.update", id, map[string]any{
			"iface": p.Iface, "cycle_kind": p.CycleKind, "quota_bytes": p.QuotaBytes, "direction": p.Direction,
		})
		return l.writeStatus(w, r, id)
	})

	s.Handle("DELETE /api/v1/devices/{id}/traffic", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		id, err := l.pathDevice(r)
		if err != nil {
			return err
		}
		existed, err := l.DeletePlan(r.Context(), id)
		if err != nil {
			return err
		}
		if !existed {
			return notFound("traffic plan not configured")
		}
		audit(r, "traffic.delete", id, map[string]any{})
		w.WriteHeader(http.StatusNoContent)
		return nil
	})

	s.Handle("POST /api/v1/devices/{id}/traffic/calibrate", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		id, err := l.pathDevice(r)
		if err != nil {
			return err
		}
		var in calibrateInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		if in.UsedBytes == nil || *in.UsedBytes < 0 || *in.UsedBytes > maxInputBytes {
			return badRequest("used_bytes is required and must be between 0 and 2^53")
		}
		if err := l.Calibrate(r.Context(), id, *in.UsedBytes); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return notFound("traffic plan not configured")
			}
			return err
		}
		audit(r, "traffic.calibrate", id, map[string]any{"used_bytes": *in.UsedBytes})
		return l.writeStatus(w, r, id)
	})

	s.Handle("POST /api/v1/devices/{id}/traffic/reset", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		id, err := l.pathDevice(r)
		if err != nil {
			return err
		}
		switch err := l.Reset(r.Context(), id); {
		case errors.Is(err, store.ErrNotFound):
			return notFound("traffic plan not configured")
		case errors.Is(err, ErrNotResettable):
			return api.Error(http.StatusConflict, "conflict", "monthly cycles follow the calendar and cannot be reset; use calibrate instead")
		case err != nil:
			return err
		}
		audit(r, "traffic.reset", id, map[string]any{})
		return l.writeStatus(w, r, id)
	})

	s.Handle("GET /api/v1/devices/{id}/traffic/history", auth.RoleViewer, l.handleHistory)
}

// pathDevice parses {id} and makes sure the device exists. Like every other
// {id} route, anything but a positive integer is a 404.
func (l *Ledger) pathDevice(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, notFound("device not found")
	}
	if _, err := l.st.GetDevice(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return 0, notFound("device not found")
		}
		return 0, err
	}
	return id, nil
}

func (l *Ledger) writeStatus(w http.ResponseWriter, r *http.Request, deviceID int64) error {
	s, err := l.Status(r.Context(), deviceID)
	if errors.Is(err, store.ErrNotFound) {
		api.WriteJSON(w, http.StatusOK, statusJSON{Configured: false})
		return nil
	}
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, toStatusJSON(s))
	return nil
}

func (l *Ledger) handleHistory(w http.ResponseWriter, r *http.Request) error {
	id, err := l.pathDevice(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	limit := defaultLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			return badRequest("limit must be between 1 and 200")
		}
		limit = n
	}
	var before int64
	if v := q.Get("cursor"); v != "" {
		before, err = strconv.ParseInt(v, 10, 64)
		if err != nil || before <= 0 {
			return badRequest("invalid cursor")
		}
	}

	out := historyJSON{Items: []cycleJSON{}}
	p, err := l.st.GetTrafficPlan(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		api.WriteJSON(w, http.StatusOK, out)
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := l.st.ListTrafficUsage(r.Context(), id, before, limit+1)
	if err != nil {
		return err
	}
	if before == 0 {
		// The first page starts with the current cycle, as GET .../traffic
		// shows it: with zero usage when nothing was recorded in it yet.
		if cur := CycleStartMS(p, l.clk.Now().UnixMilli()); len(rows) == 0 || rows[0].CycleStart < cur {
			rows = append([]store.TrafficUsage{{DeviceID: id, CycleStart: cur}}, rows...)
		}
	}
	if len(rows) > limit {
		rows = rows[:limit]
		next := strconv.FormatInt(rows[limit-1].CycleStart, 10)
		out.NextCursor = &next
	}
	// A cycle ends where the next newer one starts. For the newest row there is
	// no newer one, so its end is the scheduled end of its cycle (none for manual).
	newerStart := before
	for i := range rows {
		u := &rows[i]
		var end *int64
		if newerStart > 0 {
			v := newerStart
			end = &v
		} else if v, ok := CycleEndMS(p, u.CycleStart); ok {
			end = &v
		}
		out.Items = append(out.Items, toCycleJSON(p.Direction, u, end))
		newerStart = u.CycleStart
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}
