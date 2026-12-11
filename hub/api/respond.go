package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	maxBodyBytes = 1 << 20
	defaultLimit = 50
	maxLimit     = 200
)

// apiError is the error type produced by Error and rendered by Handle.
type apiError struct {
	Status  int
	Code    string
	Message string
}

func (e *apiError) Error() string { return e.Code + ": " + e.Message }

// Error builds an error that Handle renders as
// {"error": {"code": code, "message": message}} with the given status.
func Error(status int, code, message string) error {
	return &apiError{Status: status, Code: code, Message: message}
}

func badRequest(message string) error { return Error(http.StatusBadRequest, "bad_request", message) }
func notFound() error                 { return Error(http.StatusNotFound, "not_found", "not found") }

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("api: encode response", "err", err)
	}
}

// writeError renders any error. *auth.LockedError maps to 429 "locked" with
// a Retry-After header; store.ErrNotFound, store.ErrConflict and
// store.ErrLastAdmin map to 404, 409 and 409 "last_admin"; everything that
// is not an apiError becomes a 500 whose details go to the log only.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apiError
	var locked *auth.LockedError
	switch {
	case errors.As(err, &ae):
	case errors.As(err, &locked):
		w.Header().Set("Retry-After", strconv.FormatInt(retryAfterSeconds(locked.Until, requestNow(r)), 10))
		ae = &apiError{http.StatusTooManyRequests, "locked", "too many failed sign-in attempts; try again later"}
	case errors.Is(err, store.ErrNotFound):
		ae = &apiError{http.StatusNotFound, "not_found", "not found"}
	case errors.Is(err, store.ErrConflict):
		ae = &apiError{http.StatusConflict, "conflict", "already exists"}
	case errors.Is(err, store.ErrLastAdmin):
		ae = &apiError{http.StatusConflict, "last_admin", "at least one enabled administrator must remain"}
	default:
		slog.Error("api: internal error", "method", r.Method, "path", logPath(r.URL.Path), "err", err)
		ae = &apiError{http.StatusInternalServerError, "internal", "internal error"}
	}
	WriteJSON(w, ae.Status, errorBody{errorDetail{ae.Code, ae.Message}})
}

// logPath hides the heartbeat token of /api/v1/push/{token} in log output:
// the token is the only credential of a push probe.
func logPath(p string) string {
	const prefix = "/api/v1/push/"
	if strings.HasPrefix(p, prefix) {
		return prefix + "***"
	}
	return p
}

// retryAfterSeconds is the Retry-After value for a lockout ending at until:
// whole seconds, rounded up, at least 1.
func retryAfterSeconds(until, now time.Time) int64 {
	d := until.Sub(now)
	if d <= 0 {
		return 1
	}
	secs := int64(d / time.Second)
	if d%time.Second != 0 {
		secs++
	}
	return max(secs, 1)
}

func isJSONContent(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/json"
}

// DecodeJSON reads a JSON request body into v. It requires
// Content-Type: application/json, caps the body at 1 MiB, rejects unknown
// fields and trailing data, and returns errors built with Error.
func DecodeJSON(r *http.Request, v any) error {
	if !isJSONContent(r) {
		return Error(http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json")
	}
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return Error(http.StatusRequestEntityTooLarge, "too_large", "request body exceeds 1 MiB")
		}
		return badRequest("invalid JSON body: " + err.Error())
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return badRequest("invalid JSON body: unexpected data after the first value")
	}
	return nil
}

// list is the envelope of every list response.
type list[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// newList wraps items (never encoding null for an empty list) without a next page.
func newList[T any](items []T) list[T] {
	if items == nil {
		items = []T{}
	}
	return list[T]{Items: items}
}

// pathID parses a positive integer path wildcard; anything else is a 404.
func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, notFound()
	}
	return id, nil
}

// pageParams reads ?limit= (default 50, 1–200) and ?cursor=.
func pageParams(r *http.Request) (limit int, cursor string, err error) {
	q := r.URL.Query()
	limit = defaultLimit
	if raw := q.Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > maxLimit {
			return 0, "", badRequest("limit must be between 1 and 200")
		}
	}
	return limit, q.Get("cursor"), nil
}

// rangeParams reads ?from= and ?to= (Unix ms). Defaults: to = now, from = to − 1 h.
func rangeParams(r *http.Request, nowMS int64) (from, to int64, err error) {
	q := r.URL.Query()
	to = nowMS
	if raw := q.Get("to"); raw != "" {
		if to, err = strconv.ParseInt(raw, 10, 64); err != nil {
			return 0, 0, badRequest("to must be a Unix timestamp in milliseconds")
		}
	}
	from = to - 3600_000
	if raw := q.Get("from"); raw != "" {
		if from, err = strconv.ParseInt(raw, 10, 64); err != nil {
			return 0, 0, badRequest("from must be a Unix timestamp in milliseconds")
		}
	}
	if from < 0 || from >= to {
		return 0, 0, badRequest("from must be earlier than to")
	}
	return from, to, nil
}
