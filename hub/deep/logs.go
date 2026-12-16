package deep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	defaultLogTail = 100
	ssePing        = 20 * time.Second

	// sseWriteTimeout bounds each write of the stream, like the phase-1
	// event stream (hub/stream), so a half-open peer cannot hold the stream
	// and its agent slot until the OS TCP timeout. It is an I/O deadline and
	// uses real time.
	sseWriteTimeout = 30 * time.Second

	// eof reasons set by this package.
	reasonShutdown     = "hub shutting down"
	reasonRevoked      = "credentials no longer valid"
	reasonRecheckError = "credentials could not be checked"
)

type logEvent struct {
	TS   int64  `json:"ts"`
	Text string `json:"text"`
}

type eofEvent struct {
	Error string `json:"error"`
}

// splitUTF8 cuts b so that the first part does not end in the middle of a
// UTF-8 sequence. rest holds the at most three bytes of the unfinished one.
func splitUTF8(b []byte) (complete, rest []byte) {
	for i := 1; i < utf8.UTFMax && i <= len(b); i++ {
		c := b[len(b)-i]
		if !utf8.RuneStart(c) {
			continue // continuation byte: keep looking for its lead byte
		}
		need := 1
		switch {
		case c >= 0xF0:
			need = 4
		case c >= 0xE0:
			need = 3
		case c >= 0xC0:
			need = 2
		}
		if i < need {
			return b[:len(b)-i], b[len(b)-i:]
		}
		break
	}
	return b, nil
}

func parseLogQuery(r *http.Request) (tail uint32, follow bool, err error) {
	q := r.URL.Query()
	tail, follow = defaultLogTail, true
	if v := q.Get("tail"); v != "" {
		n, perr := strconv.ParseUint(v, 10, 32)
		if perr != nil || n > validate.MaxLogTail {
			return 0, false, api.Error(http.StatusBadRequest, "bad_request", "tail must be an integer between 0 and 1000")
		}
		tail = uint32(n)
	}
	switch q.Get("follow") {
	case "", "true", "1":
	case "false", "0":
		follow = false
	default:
		return 0, false, api.Error(http.StatusBadRequest, "bad_request", "follow must be true or false")
	}
	return tail, follow, nil
}

// sseWriter writes the frames of one event stream, each under its own write
// deadline, and flushes after every frame. Once a write fails every later
// call reports false.
type sseWriter struct {
	w  io.Writer
	rc *http.ResponseController
	ok bool
}

func (e *sseWriter) frame(s string) bool {
	if !e.ok {
		return false
	}
	// Errors (http.ErrNotSupported on recorders) are ignored.
	_ = e.rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	if _, err := io.WriteString(e.w, s); err != nil {
		e.ok = false
		return false
	}
	if err := e.rc.Flush(); err != nil {
		e.ok = false
	}
	return e.ok
}

func (e *sseWriter) event(name string, v any) bool {
	js, err := json.Marshal(v)
	if err != nil {
		return false
	}
	return e.frame(fmt.Sprintf("event: %s\ndata: %s\n\n", name, js))
}

// startStream sends the event-stream headers.
func startStream(w http.ResponseWriter) *sseWriter {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no") // nginx: do not buffer
	e := &sseWriter{w: w, rc: http.NewResponseController(w), ok: true}
	// The per-frame deadline replaces the server-wide write timeout, which
	// must not cut a stream that lasts up to 30 minutes.
	_ = e.rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	w.WriteHeader(http.StatusOK)
	if err := e.rc.Flush(); err != nil {
		e.ok = false
	}
	return e
}

// acceptsEventStream reports whether the Accept header names
// text/event-stream, as EventSource always sends it.
func acceptsEventStream(h http.Header) bool {
	for _, v := range h.Values("Accept") {
		for _, part := range strings.Split(v, ",") {
			mt, _, _ := strings.Cut(part, ";")
			if strings.EqualFold(strings.TrimSpace(mt), "text/event-stream") {
				return true
			}
		}
	}
	return false
}

// eventSourceRequest reports whether a cookie-authenticated request looks
// like the panel's own EventSource: it asks for text/event-stream, and when
// the browser says where it came from (Sec-Fetch-Site), it came from this
// origin. A link that a signed-in operator opens from another site is a
// top-level navigation (Accept: text/html, Sec-Fetch-Site: cross-site): it
// must not send a LogRequest, write an audit entry in the operator's name
// or hold one of the agent's stream slots. Accept alone is not enough, as a
// page on a sibling host (same-site, so the Lax cookie is sent) may set it
// on a fetch without a preflight.
func eventSourceRequest(r *http.Request) bool {
	if !acceptsEventStream(r.Header) {
		return false
	}
	site := r.Header.Get("Sec-Fetch-Site")
	return site == "" || site == "same-origin"
}

// checkLogAccess applies the rules every log stream shares before anything
// else is looked at: the caller is authenticated, a read-scope token is
// refused (what names the logs in the message), and a session request must
// be the panel's own EventSource.
func checkLogAccess(r *http.Request, what string) error {
	p, ok := auth.FromContext(r.Context())
	if !ok {
		// Handle has authenticated the request; this cannot happen.
		return api.Error(http.StatusUnauthorized, "unauthorized", "sign in or send a valid API token")
	}
	// Logs may hold secrets: a read-scope token never gets them, whatever
	// its user's role (user decision D3).
	if p.ReadOnly {
		return api.Error(http.StatusForbidden, "read_only_token", what+" need a session or an API token with the write scope")
	}
	if !p.ViaToken && !eventSourceRequest(r) {
		return api.Error(http.StatusForbidden, "event_stream_required",
			"with a session, open the log stream from the panel (EventSource: Accept: text/event-stream, same origin)")
	}
	return nil
}

// logStreamRequest is what one kind of log stream adds to serveLogStream.
type logStreamRequest struct {
	// open asks the agent for the stream.
	open func(ctx context.Context) (*ingest.LogStream, error)
	// noCapability is the message of 409 capability_missing.
	noCapability string
	// auditAction and auditDetail describe the audit entry written once the
	// stream is open.
	auditAction string
	auditDetail map[string]any
	// decode turns one event of the agent stream into the data of zero or
	// more "log" events. It is called for every event in order, including
	// the final one (EOF set), and may keep state between calls.
	decode func(ev ingest.LogEvent) []any
}

// serveLogStream opens a log stream of device id and relays it as server-sent
// events: "log" events, ": ping" comments that also re-check the caller's
// credentials, and a final "eof". The request has passed checkLogAccess and
// its parameters have been validated.
func (s *Service) serveLogStream(w http.ResponseWriter, r *http.Request, id int64, req logStreamRequest) error {
	select {
	case <-s.done:
		// The hub is stopping: end at once, without bothering the agent.
		// An eof (not an error status) keeps the browser from retrying.
		startStream(w).event("eof", eofEvent{Error: reasonShutdown})
		return nil
	default:
	}

	stream, err := req.open(r.Context())
	switch {
	case err == nil:
	case errors.Is(err, ingest.ErrInvalidLogRequest):
		return api.Error(http.StatusBadRequest, "bad_request", "invalid log request")
	case errors.Is(err, store.ErrNotFound):
		return errDeviceNotFound()
	case errors.Is(err, ingest.ErrNoCapability):
		return api.Error(http.StatusConflict, "capability_missing", req.noCapability)
	case errors.Is(err, ingest.ErrAgentOffline):
		return api.Error(http.StatusConflict, "agent_offline", "the agent is offline")
	case errors.Is(err, ingest.ErrTooManyStreams):
		return api.Error(http.StatusTooManyRequests, "too_many_streams", "this agent already serves 4 log streams")
	default:
		return err
	}
	defer s.logs.CloseLog(stream)

	s.srv.Audit(r, req.auditAction, "device:"+strconv.FormatInt(id, 10), req.auditDetail)

	// From here on the response is a stream: errors can no longer be
	// reported as JSON, so the handler always returns nil.
	out := startStream(w)
	if !out.ok {
		return nil
	}

	ping := s.clk.NewTicker(ssePing)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case <-s.done:
			out.event("eof", eofEvent{Error: reasonShutdown})
			return nil
		case <-ping.C():
			// The stream outlives the request's authentication check:
			// logout, a revoked session or token, a disabled user and a
			// role below operator end it within one ping interval. A
			// failed check (database error) ends it too, with its own
			// reason; the eof keeps the browser from reconnecting.
			if err := s.srv.Recheck(r, auth.RoleOperator); err != nil {
				reason := reasonRecheckError
				if errors.Is(err, api.ErrAccessRevoked) {
					reason = reasonRevoked
				}
				out.event("eof", eofEvent{Error: reason})
				return nil
			}
			if !out.frame(": ping\n\n") {
				return nil
			}
		case ev, ok := <-stream.C:
			if !ok {
				return nil
			}
			for _, d := range req.decode(ev) {
				if !out.event("log", d) {
					return nil
				}
			}
			if ev.EOF {
				// The agent's reason (a refusal such as "system logs are
				// disabled", or a runtime error) reaches the viewer here;
				// ingest has cleaned it.
				out.event("eof", eofEvent{Error: ev.Err})
				return nil
			}
		}
	}
}

func (s *Service) containerLogs(w http.ResponseWriter, r *http.Request) error {
	if err := checkLogAccess(r, "container logs"); err != nil {
		return err
	}
	name := r.PathValue("name")
	if !validate.ContainerName(name) {
		return api.Error(http.StatusBadRequest, "bad_request", "invalid container name")
	}
	tail, follow, err := parseLogQuery(r)
	if err != nil {
		return err
	}
	id, err := s.deviceID(r)
	if err != nil {
		return err
	}

	// Container output is passed on as it comes, except that a UTF-8
	// sequence split between two chunks is held back until it is complete.
	var carry []byte
	decode := func(ev ingest.LogEvent) []any {
		buf := append(carry, ev.Data...)
		text := buf
		carry = nil
		if !ev.EOF {
			var rest []byte
			text, rest = splitUTF8(buf)
			carry = append([]byte(nil), rest...)
		}
		if len(text) == 0 {
			return nil
		}
		return []any{logEvent{TS: s.clk.Now().UnixMilli(), Text: strings.ToValidUTF8(string(text), string(utf8.RuneError))}}
	}
	return s.serveLogStream(w, r, id, logStreamRequest{
		open: func(ctx context.Context) (*ingest.LogStream, error) {
			return s.logs.OpenLog(ctx, id, name, tail, follow)
		},
		noCapability: "the agent does not support container logs",
		auditAction:  "container.logs",
		auditDetail:  map[string]any{"container": name, "tail": tail, "follow": follow},
		decode:       decode,
	})
}
