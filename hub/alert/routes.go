package alert

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// RegisterRoutes mounts the alert-related REST routes on the API server.
func (e *Engine) RegisterRoutes(s *api.Server) {
	s.Handle("GET /api/v1/alerts", auth.RoleViewer, e.listAlerts)
	s.Handle("GET /api/v1/alerts/{id}", auth.RoleViewer, e.getAlert)
	s.Handle("POST /api/v1/alerts/{id}/ack", auth.RoleOperator, e.ackAlert(s))

	s.Handle("GET /api/v1/rules", auth.RoleViewer, e.listRules)
	s.Handle("POST /api/v1/rules", auth.RoleOperator, e.createRule(s))
	s.Handle("PUT /api/v1/rules/{id}", auth.RoleOperator, e.updateRule(s))
	s.Handle("DELETE /api/v1/rules/{id}", auth.RoleOperator, e.deleteRule(s))

	s.Handle("GET /api/v1/channels", auth.RoleOperator, e.listChannels)
	s.Handle("POST /api/v1/channels", auth.RoleOperator, e.createChannel(s))
	s.Handle("PUT /api/v1/channels/{id}", auth.RoleOperator, e.updateChannel(s))
	s.Handle("DELETE /api/v1/channels/{id}", auth.RoleOperator, e.deleteChannel(s))
	s.Handle("POST /api/v1/channels/{id}/test", auth.RoleOperator, e.testChannel(s))

	s.Handle("GET /api/v1/silences", auth.RoleViewer, e.listActiveSilences)
	s.Handle("POST /api/v1/silences", auth.RoleOperator, e.createSilence(s))
	s.Handle("DELETE /api/v1/silences/{id}", auth.RoleOperator, e.deleteSilence(s))
}

// listJSON is the list envelope of the REST API. A nil NextCursor encodes as
// null: there is no next page (unpaginated lists always leave it nil).
type listJSON[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func badRequest(format string, args ...any) error {
	return api.Error(http.StatusBadRequest, "bad_request", fmt.Sprintf(format, args...))
}

func notFound(what string) error {
	return api.Error(http.StatusNotFound, "not_found", what+" not found")
}

// pathID reads the {id} path value with api.ParseID; anything else is a 404.
func pathID(r *http.Request) (int64, error) {
	id, ok := api.ParseID(r.PathValue("id"))
	if !ok {
		return 0, notFound("resource")
	}
	return id, nil
}

func username(r *http.Request) string {
	if p, ok := auth.FromContext(r.Context()); ok && p != nil {
		return p.Username
	}
	return ""
}

// checkScope validates the scope of a rule or silence (see CheckScope).
func (e *Engine) checkScope(ctx context.Context, scopeType, scopeValue string) (string, error) {
	return CheckScope(ctx, e.st, scopeType, scopeValue)
}

// CheckScope validates the scope of a rule, silence or report and returns
// the canonical scope value: a group name without surrounding spaces, a
// device id in plain decimal. An invalid scope is a 400 bad_request API error.
func CheckScope(ctx context.Context, st *store.Store, scopeType, scopeValue string) (string, error) {
	switch scopeType {
	case "global":
		if scopeValue != "" {
			return "", badRequest("scope_value must be empty for the global scope")
		}
		return "", nil
	case "group":
		scopeValue = strings.TrimSpace(scopeValue)
		if scopeValue == "" || len(scopeValue) > 64 {
			return "", badRequest("scope_value must be a group name of 1-64 bytes")
		}
		return scopeValue, nil
	case "device":
		id, err := strconv.ParseInt(scopeValue, 10, 64)
		if err != nil || id <= 0 {
			return "", badRequest("scope_value must be a device id")
		}
		if _, err := st.GetDevice(ctx, id); errors.Is(err, store.ErrNotFound) {
			return "", badRequest("device %d does not exist", id)
		} else if err != nil {
			return "", err
		}
		return strconv.FormatInt(id, 10), nil
	}
	return "", badRequest("scope_type must be global, group or device")
}
