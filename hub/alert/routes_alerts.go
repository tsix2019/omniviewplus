package alert

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func (e *Engine) listAlerts(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	f := store.AlertFilter{State: q.Get("state"), Limit: 50}
	switch f.State {
	case "":
		f.State = "all"
	case "firing", "resolved", "all":
	default:
		return badRequest("state must be firing, resolved or all")
	}
	if v := q.Get("device"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return badRequest("device must be a device id")
		}
		f.DeviceID = id
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return badRequest("limit must be a positive integer")
		}
		f.Limit = min(n, 200)
	}
	if v := q.Get("cursor"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return badRequest("invalid cursor")
		}
		f.BeforeID = id
	}
	items, next, err := e.st.ListAlerts(r.Context(), f)
	if err != nil {
		return err
	}
	out := listJSON[alertJSON]{Items: make([]alertJSON, 0, len(items))}
	for i := range items {
		out.Items = append(out.Items, toAlertJSON(&items[i]))
	}
	if next > 0 {
		c := strconv.FormatInt(next, 10)
		out.NextCursor = &c
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

// ackAlert records who acknowledged an alert. The engine stops repeating an
// acknowledged alert, so the in-memory copy is updated as well.
func (e *Engine) ackAlert(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		by, now := username(r), e.clk.Now().UnixMilli()
		if err := e.st.AckAlert(r.Context(), id, by, now); errors.Is(err, store.ErrNotFound) {
			return notFound("alert")
		} else if err != nil {
			return err
		}
		// Audit before anything else can fail: the acknowledgement is stored.
		s.Audit(r, "alert.ack", strconv.FormatInt(id, 10), nil)
		e.mu.Lock()
		for _, st := range e.states {
			if st.alert != nil && st.alert.ID == id {
				st.alert.AckedBy, st.alert.AckedAt = by, &now
			}
		}
		e.mu.Unlock()
		a, err := e.st.GetAlert(r.Context(), id)
		if err != nil {
			return err
		}
		api.WriteJSON(w, http.StatusOK, toAlertJSON(a))
		return nil
	}
}
