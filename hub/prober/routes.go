package prober

import (
	"errors"
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/api"
)

// RegisterRoutes adds the public heartbeat endpoint of push probes. The
// token in the path is the only credential.
func (p *Prober) RegisterRoutes(s *api.Server) {
	s.HandlePublic("GET /api/v1/push/{token}", p.handleBeat)
	s.HandlePublic("POST /api/v1/push/{token}", p.handleBeat)
}

// writeBeatError writes the API's uniform error body. HandlePublic takes a
// plain http.HandlerFunc, so this handler renders its own errors.
func writeBeatError(w http.ResponseWriter, status int, code, message string) {
	api.WriteJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func (p *Prober) handleBeat(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		// ServeMux routes HEAD to the GET pattern; a HEAD must not count
		// as a heartbeat.
		w.Header().Set("Allow", "GET, POST")
		writeBeatError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET or POST")
		return
	}
	q := r.URL.Query()
	var down bool
	switch q.Get("status") {
	case "", "up":
	case "down":
		down = true
	default:
		writeBeatError(w, http.StatusBadRequest, "bad_request", "status must be up or down")
		return
	}
	err := p.Beat(r.Context(), r.PathValue("token"), down, q.Get("msg"))
	switch {
	case errors.Is(err, ErrUnknownToken):
		// The same answer for an unknown token and a disabled probe.
		writeBeatError(w, http.StatusNotFound, "not_found", "unknown heartbeat token")
	case errors.Is(err, ErrRateLimited):
		w.Header().Set("Retry-After", "60")
		writeBeatError(w, http.StatusTooManyRequests, "rate_limited", "too many heartbeats for this token, at most 60 per minute")
	case err != nil:
		p.log.Error("prober: recording a heartbeat failed", "err", err) // never log the token or the path
		writeBeatError(w, http.StatusInternalServerError, "internal", "internal error")
	default:
		api.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}
