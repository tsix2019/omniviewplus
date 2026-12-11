package alert

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// maxSilence is the longest one-shot silence that can be created.
const maxSilence = 366 * 24 * time.Hour

type silenceJSON struct {
	ID          int64  `json:"id"`
	ScopeType   string `json:"scope_type"`
	ScopeValue  string `json:"scope_value"`
	StartsAt    int64  `json:"starts_at"`
	EndsAt      int64  `json:"ends_at"`
	Reason      string `json:"reason"`
	CreatedBy   string `json:"created_by"`
	CreatedAt   int64  `json:"created_at"`
	Recur       string `json:"recur"`
	Weekdays    int    `json:"weekdays"`
	StartMinute int    `json:"start_minute"`
	DurationMin int    `json:"duration_min"`
	TZ          string `json:"tz"`
	Active      bool   `json:"active"`
}

type silenceInput struct {
	ScopeType   string `json:"scope_type"`
	ScopeValue  string `json:"scope_value"`
	StartsAt    int64  `json:"starts_at"`
	EndsAt      int64  `json:"ends_at"`
	Reason      string `json:"reason"`
	Recur       string `json:"recur"`
	Weekdays    int    `json:"weekdays"`
	StartMinute int    `json:"start_minute"`
	DurationMin int    `json:"duration_min"`
	TZ          string `json:"tz"`
}

func toSilenceJSON(s *store.Silence, now time.Time) silenceJSON {
	tz := s.TZ
	if tz == "" {
		tz = "UTC"
	}
	return silenceJSON{
		ID: s.ID, ScopeType: s.ScopeType, ScopeValue: s.ScopeValue, StartsAt: s.StartsAt, EndsAt: s.EndsAt,
		Reason: s.Reason, CreatedBy: s.CreatedBy, CreatedAt: s.CreatedAt,
		Recur: s.Recur, Weekdays: s.Weekdays, StartMinute: s.StartMinute, DurationMin: s.DurationMin, TZ: tz,
		Active: SilenceActive(s, now),
	}
}

// listActiveSilences returns the silences that have not ended yet; a
// recurring silence without an end never ends. (The name listSilences is
// taken by the Engine field the evaluation cycle reads through.)
func (e *Engine) listActiveSilences(w http.ResponseWriter, r *http.Request) error {
	silences, err := e.st.ListSilences(r.Context())
	if err != nil {
		return err
	}
	now := e.clk.Now()
	nowMS := now.UnixMilli()
	out := listJSON[silenceJSON]{Items: make([]silenceJSON, 0, len(silences))}
	for i := range silences {
		sl := &silences[i]
		if sl.EndsAt > nowMS || (sl.Recur != "" && sl.EndsAt == 0) {
			out.Items = append(out.Items, toSilenceJSON(sl, now))
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

// silenceScope validates the scope of a silence and returns the canonical
// scope value. On top of the rule scopes a silence may target one probe,
// which must exist.
func (e *Engine) silenceScope(ctx context.Context, scopeType, scopeValue string) (string, error) {
	switch scopeType {
	case "global", "group", "device":
		return e.checkScope(ctx, scopeType, scopeValue)
	case "probe":
		id, err := strconv.ParseInt(scopeValue, 10, 64)
		if err != nil || id <= 0 {
			return "", badRequest("scope_value must be a probe id")
		}
		if _, err := e.st.ProbeByID(ctx, id); errors.Is(err, store.ErrNotFound) {
			return "", badRequest("probe %d does not exist", id)
		} else if err != nil {
			return "", err
		}
		return strconv.FormatInt(id, 10), nil
	}
	return "", badRequest("scope_type must be global, group, device or probe")
}

// checkWindow validates the recurrence fields of a recurring silence and
// fills in the default time zone.
func checkWindow(sl *store.Silence, nowMS int64) error {
	switch sl.Recur {
	case "daily":
		if sl.Weekdays != 0 {
			return badRequest("weekdays must be 0 for a daily silence")
		}
	case "weekly":
		if sl.Weekdays < 1 || sl.Weekdays > 127 {
			return badRequest("weekdays must be a bit mask of 1-127 (bit 0 = Monday) for a weekly silence")
		}
	default:
		return badRequest("recur must be empty, daily or weekly")
	}
	if sl.StartMinute < 0 || sl.StartMinute > minutesPerDay-1 {
		return badRequest("start_minute must be 0-1439")
	}
	if sl.DurationMin < 1 || sl.DurationMin > minutesPerDay {
		return badRequest("duration_min must be 1-1440")
	}
	if sl.TZ == "" {
		sl.TZ = "UTC"
	}
	// "Local" would follow the hub's own zone setting, which may change
	// under the stored silence.
	if len(sl.TZ) > 64 || sl.TZ == "Local" || !zoneNameSyntax(sl.TZ) {
		return badRequest("tz must be an IANA time zone name such as Asia/Shanghai")
	}
	if _, err := loadLocation(sl.TZ); err != nil {
		return badRequest("tz must be an IANA time zone name such as Asia/Shanghai")
	}
	if sl.EndsAt != 0 && (sl.EndsAt <= sl.StartsAt || sl.EndsAt <= nowMS) {
		return badRequest("ends_at must be 0 (no end) or after starts_at and in the future")
	}
	return nil
}

// zoneNameSyntax reports whether name looks like a canonical IANA zone
// name: segments separated by "/", none empty, "." or "..", each made of
// letters, digits, "_", "+" and "-". A zoneinfo directory would also load path
// variants such as "Asia//Shanghai" or "./Asia/Shanghai"; stored, they would
// not load on a hub that has only the embedded database, and each variant
// would take its own place in the zone cache.
func zoneNameSyntax(name string) bool {
	for seg := range strings.SplitSeq(name, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
		for _, c := range []byte(seg) {
			ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '+' || c == '-'
			if !ok {
				return false
			}
		}
	}
	return true
}

func (e *Engine) createSilence(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var in silenceInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		now := e.clk.Now()
		nowMS := now.UnixMilli()
		sl := store.Silence{
			ScopeType: in.ScopeType, StartsAt: in.StartsAt, EndsAt: in.EndsAt, Reason: display.Clean(in.Reason, 1024),
			CreatedBy: username(r), CreatedAt: nowMS,
			Recur: in.Recur, Weekdays: in.Weekdays, StartMinute: in.StartMinute, DurationMin: in.DurationMin, TZ: in.TZ,
		}
		scopeValue, err := e.silenceScope(r.Context(), in.ScopeType, in.ScopeValue)
		if err != nil {
			return err
		}
		sl.ScopeValue = scopeValue
		if sl.StartsAt < 0 {
			return badRequest("starts_at must not be negative")
		}
		if sl.StartsAt == 0 {
			sl.StartsAt = nowMS
		}
		if sl.Recur == "" {
			if sl.Weekdays != 0 || sl.StartMinute != 0 || sl.DurationMin != 0 || (sl.TZ != "" && sl.TZ != "UTC") {
				return badRequest("weekdays, start_minute, duration_min and tz only apply to a recurring silence (recur daily or weekly)")
			}
			sl.TZ = "UTC"
			if sl.EndsAt <= sl.StartsAt || sl.EndsAt <= nowMS {
				return badRequest("ends_at must be after starts_at and in the future")
			}
			if sl.EndsAt-sl.StartsAt > maxSilence.Milliseconds() {
				return badRequest("a silence can last at most 366 days")
			}
		} else if err := checkWindow(&sl, nowMS); err != nil {
			return err
		}
		// The reason was cleaned of control and bidi characters above; the
		// limit applies to what is stored.
		if len(sl.Reason) > 200 {
			return badRequest("reason must be at most 200 bytes")
		}
		id, err := e.st.CreateSilence(r.Context(), &sl)
		if err != nil {
			return err
		}
		sl.ID = id
		s.Audit(r, "silence.create", strconv.FormatInt(id, 10), map[string]any{
			"scope_type": sl.ScopeType, "scope_value": sl.ScopeValue, "starts_at": sl.StartsAt, "ends_at": sl.EndsAt,
			"recur": sl.Recur, "weekdays": sl.Weekdays, "start_minute": sl.StartMinute, "duration_min": sl.DurationMin,
			"tz": sl.TZ,
		})
		api.WriteJSON(w, http.StatusCreated, toSilenceJSON(&sl, now))
		return nil
	}
}

// deleteSilence ends a silence early. Alerts that fired during it and are
// still firing are announced on the next evaluation cycle.
func (e *Engine) deleteSilence(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		// The store has no single-silence read; the table holds few rows.
		silences, err := e.st.ListSilences(r.Context())
		if err != nil {
			return err
		}
		var old *store.Silence
		for i := range silences {
			if silences[i].ID == id {
				old = &silences[i]
				break
			}
		}
		if old == nil {
			return notFound("silence")
		}
		if err := e.st.DeleteSilence(r.Context(), id); errors.Is(err, store.ErrNotFound) {
			return notFound("silence")
		} else if err != nil {
			return err
		}
		s.Audit(r, "silence.delete", strconv.FormatInt(id, 10), map[string]any{
			"scope_type": old.ScopeType, "scope_value": old.ScopeValue,
		})
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}
