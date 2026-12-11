package alert

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// maxSilence is the longest silence that can be created.
const maxSilence = 366 * 24 * time.Hour

type silenceJSON struct {
	ID         int64  `json:"id"`
	ScopeType  string `json:"scope_type"`
	ScopeValue string `json:"scope_value"`
	StartsAt   int64  `json:"starts_at"`
	EndsAt     int64  `json:"ends_at"`
	Reason     string `json:"reason"`
	CreatedBy  string `json:"created_by"`
	CreatedAt  int64  `json:"created_at"`
}

type silenceInput struct {
	ScopeType  string `json:"scope_type"`
	ScopeValue string `json:"scope_value"`
	StartsAt   int64  `json:"starts_at"`
	EndsAt     int64  `json:"ends_at"`
	Reason     string `json:"reason"`
}

func toSilenceJSON(s *store.Silence) silenceJSON {
	return silenceJSON{
		ID: s.ID, ScopeType: s.ScopeType, ScopeValue: s.ScopeValue, StartsAt: s.StartsAt, EndsAt: s.EndsAt,
		Reason: s.Reason, CreatedBy: s.CreatedBy, CreatedAt: s.CreatedAt,
	}
}

// listActiveSilences returns the silences that have not ended yet. (The name
// listSilences is taken by the Engine field the evaluation cycle reads through.)
func (e *Engine) listActiveSilences(w http.ResponseWriter, r *http.Request) error {
	silences, err := e.st.ListSilences(r.Context())
	if err != nil {
		return err
	}
	now := e.clk.Now().UnixMilli()
	out := listJSON[silenceJSON]{Items: make([]silenceJSON, 0, len(silences))}
	for i := range silences {
		if silences[i].EndsAt > now {
			out.Items = append(out.Items, toSilenceJSON(&silences[i]))
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (e *Engine) createSilence(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var in silenceInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		now := e.clk.Now().UnixMilli()
		sl := store.Silence{
			ScopeType: in.ScopeType, StartsAt: in.StartsAt, EndsAt: in.EndsAt, Reason: display.Clean(in.Reason, 1024),
			CreatedBy: username(r), CreatedAt: now,
		}
		scopeValue, err := e.checkScope(r.Context(), in.ScopeType, in.ScopeValue)
		if err != nil {
			return err
		}
		sl.ScopeValue = scopeValue
		if sl.StartsAt < 0 {
			return badRequest("starts_at must not be negative")
		}
		if sl.StartsAt == 0 {
			sl.StartsAt = now
		}
		if sl.EndsAt <= sl.StartsAt || sl.EndsAt <= now {
			return badRequest("ends_at must be after starts_at and in the future")
		}
		if sl.EndsAt-sl.StartsAt > maxSilence.Milliseconds() {
			return badRequest("a silence can last at most 366 days")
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
		})
		api.WriteJSON(w, http.StatusCreated, toSilenceJSON(&sl))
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
