package report

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/alert"
	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/tzname"
)

// maxNameBytes caps a report name. The name goes into the mail subject
// (Q-encoded, unfolded): 100 bytes keep that line far below the 998
// characters RFC 5322 allows, whatever the script.
const maxNameBytes = 100

// RegisterRoutes adds the report API (phase 5 spec, section 5). Every route
// needs the operator role.
func (s *Service) RegisterRoutes(srv *api.Server) {
	srv.Handle("GET /api/v1/reports", auth.RoleOperator, s.listReports)
	srv.Handle("POST /api/v1/reports", auth.RoleOperator, s.createReport(srv))
	srv.Handle("PUT /api/v1/reports/{id}", auth.RoleOperator, s.updateReport(srv))
	srv.Handle("DELETE /api/v1/reports/{id}", auth.RoleOperator, s.deleteReport(srv))
	srv.Handle("POST /api/v1/reports/{id}/send-now", auth.RoleOperator, s.sendNow(srv))
	srv.Handle("GET /api/v1/reports/{id}/history", auth.RoleOperator, s.history)
}

// listJSON is the list envelope; reports are never paged, so next_cursor is null.
type listJSON[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

type reportJSON struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Period      string  `json:"period"`
	SendWeekday int     `json:"send_weekday"`
	SendDay     int     `json:"send_day"`
	SendMinute  int     `json:"send_minute"`
	TZ          string  `json:"tz"`
	ScopeType   string  `json:"scope_type"`
	ScopeValue  string  `json:"scope_value"`
	ChannelIDs  []int64 `json:"channel_ids"`
	Locale      string  `json:"locale"`
	Enabled     bool    `json:"enabled"`
	LastSentAt  *int64  `json:"last_sent_at"`
	CreatedAt   int64   `json:"created_at"`
}

// reportInput is the body of POST and PUT. Omitted fields take the defaults
// of the reports table; send_minute and enabled are pointers because their
// zero value is a valid choice that differs from the default.
type reportInput struct {
	Name        string  `json:"name"`
	Period      string  `json:"period"`
	SendWeekday int     `json:"send_weekday"`
	SendDay     int     `json:"send_day"`
	SendMinute  *int    `json:"send_minute"`
	TZ          string  `json:"tz"`
	ScopeType   string  `json:"scope_type"`
	ScopeValue  string  `json:"scope_value"`
	ChannelIDs  []int64 `json:"channel_ids"`
	Locale      string  `json:"locale"`
	Enabled     *bool   `json:"enabled"`
}

func toReportJSON(r *store.Report) reportJSON {
	ids := r.ChannelIDs
	if ids == nil {
		ids = []int64{}
	}
	return reportJSON{ID: r.ID, Name: r.Name, Period: r.Period, SendWeekday: r.SendWeekday, SendDay: r.SendDay,
		SendMinute: r.SendMinute, TZ: r.TZ, ScopeType: r.ScopeType, ScopeValue: r.ScopeValue, ChannelIDs: ids,
		Locale: r.Locale, Enabled: r.Enabled, LastSentAt: r.LastSentAt, CreatedAt: r.CreatedAt}
}

func badRequest(format string, args ...any) error {
	return api.Error(http.StatusBadRequest, "bad_request", fmt.Sprintf(format, args...))
}

func notFound() error { return api.Error(http.StatusNotFound, "not_found", "report not found") }

// pathID reads the {id} path value with api.ParseID; anything else is a 404.
func pathID(r *http.Request) (int64, error) {
	id, ok := api.ParseID(r.PathValue("id"))
	if !ok {
		return 0, notFound()
	}
	return id, nil
}

// buildReport validates the input and applies the defaults.
func (s *Service) buildReport(ctx context.Context, in *reportInput) (store.Report, error) {
	r := store.Report{
		Name: alert.CleanName(in.Name), Period: in.Period, SendWeekday: in.SendWeekday, SendDay: in.SendDay,
		SendMinute: 540, TZ: in.TZ, ScopeType: in.ScopeType, Locale: in.Locale, Enabled: true,
	}
	if r.Name == "" || len(r.Name) > maxNameBytes {
		return r, badRequest("name must be 1-%d bytes", maxNameBytes)
	}
	if r.Period != "weekly" && r.Period != "monthly" {
		return r, badRequest("period must be weekly or monthly")
	}
	if r.SendWeekday == 0 {
		r.SendWeekday = 1
	}
	if r.SendWeekday < 1 || r.SendWeekday > 7 {
		return r, badRequest("send_weekday must be 1 (Monday) to 7 (Sunday)")
	}
	if r.SendDay == 0 {
		r.SendDay = 1
	}
	if r.SendDay < 1 || r.SendDay > 28 {
		return r, badRequest("send_day must be 1 to 28")
	}
	if in.SendMinute != nil {
		r.SendMinute = *in.SendMinute
	}
	if r.SendMinute < 0 || r.SendMinute > 1439 {
		return r, badRequest("send_minute must be 0 to 1439")
	}
	if r.TZ == "" {
		r.TZ = "UTC"
	}
	if !tzname.Valid(r.TZ) {
		return r, badRequest("tz must be an IANA time zone name such as Europe/Berlin")
	}
	scopeValue, err := alert.CheckScope(ctx, s.st, in.ScopeType, in.ScopeValue)
	if err != nil {
		return r, err
	}
	r.ScopeValue = scopeValue
	if len(in.ChannelIDs) > 0 {
		channels, err := s.st.ListChannels(ctx)
		if err != nil {
			return r, err
		}
		typeOf := make(map[int64]string, len(channels))
		for _, c := range channels {
			typeOf[c.ID] = c.Type
		}
		onlyApp := true
		for _, id := range in.ChannelIDs {
			typ, ok := typeOf[id]
			if !ok {
				return r, badRequest("channel %d does not exist", id)
			}
			onlyApp = onlyApp && typ == "app"
			if !slices.Contains(r.ChannelIDs, id) {
				r.ChannelIDs = append(r.ChannelIDs, id)
			}
		}
		// The phone app never receives reports (decision P5-f): such a
		// report would be generated and stored but reach nobody.
		if onlyApp {
			return r, badRequest("channel_ids names only app channels, which do not receive reports; add an email or chat channel")
		}
	}
	if r.Locale == "" {
		r.Locale = "en"
	}
	if !slices.Contains(Locales(), r.Locale) {
		return r, badRequest("locale must be one of %s", strings.Join(Locales(), ", "))
	}
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	// Checked by the scheduler as well; never store what it would refuse.
	if _, err := ScheduleOf(&r); err != nil {
		return r, badRequest("invalid schedule")
	}
	return r, nil
}

func (s *Service) listReports(w http.ResponseWriter, r *http.Request) error {
	reports, err := s.st.ListReports(r.Context())
	if err != nil {
		return err
	}
	out := listJSON[reportJSON]{Items: make([]reportJSON, 0, len(reports))}
	for i := range reports {
		out.Items = append(out.Items, toReportJSON(&reports[i]))
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

// The create, update and delete handlers hold s.mu while they validate and
// write (see Service.mu): a generation in progress finishes before a report
// changes, and a new report cannot take the id of one being generated.

func (s *Service) createReport(srv *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var in reportInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		rep, err := s.buildReport(r.Context(), &in)
		if err != nil {
			return err
		}
		rep.CreatedAt = s.clk.Now().UnixMilli()
		id, err := s.st.CreateReport(r.Context(), &rep)
		if err != nil {
			return err
		}
		rep.ID = id
		srv.Audit(r, "report.create", strconv.FormatInt(id, 10), map[string]any{"name": rep.Name})
		api.WriteJSON(w, http.StatusCreated, toReportJSON(&rep))
		return nil
	}
}

func (s *Service) updateReport(srv *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		var in reportInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		old, err := s.st.GetReport(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return notFound()
		} else if err != nil {
			return err
		}
		rep, err := s.buildReport(r.Context(), &in)
		if err != nil {
			return err
		}
		rep.ID, rep.CreatedAt, rep.LastSentAt = id, old.CreatedAt, old.LastSentAt
		if err := s.st.UpdateReport(r.Context(), &rep); errors.Is(err, store.ErrNotFound) {
			return notFound()
		} else if err != nil {
			return err
		}
		srv.Audit(r, "report.update", strconv.FormatInt(id, 10), map[string]any{"name": rep.Name})
		api.WriteJSON(w, http.StatusOK, toReportJSON(&rep))
		return nil
	}
}

func (s *Service) deleteReport(srv *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		old, err := s.st.GetReport(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return notFound()
		} else if err != nil {
			return err
		}
		if err := s.st.DeleteReport(r.Context(), id); errors.Is(err, store.ErrNotFound) {
			return notFound()
		} else if err != nil {
			return err
		}
		srv.Audit(r, "report.delete", strconv.FormatInt(id, 10), map[string]any{"name": old.Name})
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

// sendNowError maps the errors of SendNow to API errors. Each one means
// nothing was stored or sent.
func sendNowError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return notFound()
	case errors.Is(err, ErrDisabled):
		return api.Error(http.StatusConflict, "report_disabled", "the report is disabled; enable it first")
	case errors.Is(err, ErrRollingUp):
		return api.Error(http.StatusConflict, "rolling_up", ErrRollingUp.Error())
	case errors.Is(err, ErrChanged):
		return api.Error(http.StatusConflict, "report_changed", ErrChanged.Error()+"; try again")
	case errors.Is(err, ErrBadSchedule):
		return api.Error(http.StatusConflict, "invalid_schedule", ErrBadSchedule.Error()+"; save the report again")
	case errors.Is(err, ErrRateLimited):
		return api.Error(http.StatusTooManyRequests, "rate_limited", ErrRateLimited.Error())
	}
	return err
}

func (s *Service) sendNow(srv *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		doc, err := s.SendNow(r.Context(), id)
		if err != nil {
			return sendNowError(err)
		}
		srv.Audit(r, "report.send_now", strconv.FormatInt(id, 10),
			map[string]any{"name": doc.Name, "period_start": doc.PeriodStart})
		api.WriteJSON(w, http.StatusOK, doc)
		return nil
	}
}

func (s *Service) history(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.st.GetReport(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		return notFound()
	} else if err != nil {
		return err
	}
	docs, err := s.st.ListReportDocs(r.Context(), id)
	if err != nil {
		return err
	}
	out := listJSON[json.RawMessage]{Items: make([]json.RawMessage, 0, len(docs))}
	for _, d := range docs {
		if json.Valid([]byte(d.JSON)) {
			out.Items = append(out.Items, json.RawMessage(d.JSON))
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}
