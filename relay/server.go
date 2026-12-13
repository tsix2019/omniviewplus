package relay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

var errNotConfigured = errors.New("relay: provider not configured")

// Options configures a Server.
type Options struct {
	Senders        map[string]Sender // by provider; a missing provider answers provider_error
	Clock          clock.Clock
	Log            *slog.Logger   // nil discards
	TokenPerMinute int            // per push token, default 30
	IPPerMinute    int            // per client address (IPv6: per /64), default 600
	TrustedProxies []netip.Prefix // peers whose X-Forwarded-For is believed
	Workers        int            // concurrent sends per request, default 8
	SendTimeout    time.Duration  // per request, default 15 s
}

// Server is the relay's HTTP API. It is unauthenticated and stateless
// (P4-d): rate limits per push token and per client address are its only
// protection.
type Server struct {
	opt    Options
	tokens *Limiter
	ips    *Limiter
}

// NewServer fills in the defaults of o and returns a Server.
func NewServer(o Options) *Server {
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.Log == nil {
		o.Log = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	if o.TokenPerMinute <= 0 {
		o.TokenPerMinute = 30
	}
	if o.IPPerMinute <= 0 {
		o.IPPerMinute = 600
	}
	if o.Workers <= 0 {
		o.Workers = 8
	}
	if o.SendTimeout <= 0 {
		o.SendTimeout = 15 * time.Second
	}
	return &Server{opt: o, tokens: NewLimiter(o.Clock, o.TokenPerMinute), ips: NewLimiter(o.Clock, o.IPPerMinute)}
}

// Handler serves POST /v1/push and GET /healthz.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/push", s.handlePush)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handlePush(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req Request
	if err := dec.Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "too_large"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})
		return
	}
	if len(req.Messages) == 0 || len(req.Messages) > MaxMessages {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})
		return
	}

	ip := addrKey(s.clientIP(r))
	ctx, cancel := context.WithTimeout(r.Context(), s.opt.SendTimeout)
	defer cancel()
	results := make([]Result, len(req.Messages))
	sem := make(chan struct{}, s.opt.Workers)
	var wg sync.WaitGroup
	for i := range req.Messages {
		m := &req.Messages[i]
		if err := m.Check(); err != nil {
			results[i] = s.finish(m, err, "invalid")
			continue
		}
		// The address bucket goes first: a limited address costs the
		// token's bucket nothing.
		if !s.ips.Allow(ip) || !s.tokens.Allow(m.Provider+":"+tokenKey(m.Token)) {
			results[i] = s.finish(m, ErrThrottled, "limited")
			continue
		}
		sender := s.opt.Senders[m.Provider]
		if sender == nil {
			results[i] = s.finish(m, errNotConfigured, "not_configured")
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, m *Message) {
			defer func() { <-sem; wg.Done() }()
			results[i] = s.finish(m, sender.Send(ctx, m), "")
		}(i, m)
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, Response{Results: results})
}

func tokenKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// finish logs the outcome of one message and returns its result. Only fixed
// words, numbers and TokenTag reach the log: never the title, body, data,
// collapse key, the token itself or an underlying error's text (a transport
// error names the URL, which may carry the token).
func (s *Server) finish(m *Message, err error, stage string) Result {
	res := ResultOf(err)
	label := "ok"
	if !res.OK {
		label = res.Error
	}
	provider := m.Provider
	if provider != ProviderAPNs && provider != ProviderFCM {
		provider = "unknown"
	}
	attrs := []any{"provider", provider, "result", label, "token", TokenTag(m.Token)}
	var pe *ProviderError
	switch {
	case errors.As(err, &pe):
		attrs = append(attrs, "status", pe.Status, "reason", safeReason(pe.Reason))
	case stage != "":
		attrs = append(attrs, "reason", stage)
	case err != nil:
		attrs = append(attrs, "reason", "transport")
	}
	s.opt.Log.Info("push", attrs...)
	return res
}

// safeReason keeps provider error codes (letters, digits, underscores) and
// drops anything else.
func safeReason(reason string) string {
	if len(reason) > 64 {
		return "other"
	}
	for _, c := range reason {
		if !(c == '_' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return "other"
		}
	}
	return reason
}

// clientIP is the peer address, or for a trusted proxy the right-most
// address of X-Forwarded-For that is not a trusted proxy itself.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	peer = peer.Unmap()
	if !s.trusted(peer) {
		return peer.String()
	}
	hops := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		a = a.Unmap()
		if !s.trusted(a) {
			return a.String()
		}
		peer = a
	}
	return peer.String()
}

func (s *Server) trusted(a netip.Addr) bool {
	for _, p := range s.opt.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// addrKey maps a client address to the key its rate limit is counted
// under (D20, p4-01 preflight B4): an IPv4 address (IPv4-mapped IPv6
// included) as itself, an IPv6 address as its /64 with any zone dropped,
// so rotating addresses inside one prefix share one budget. Anything that
// is not an address is used as is.
func addrKey(client string) string {
	a, err := netip.ParseAddr(client)
	if err != nil {
		return client
	}
	a = a.Unmap()
	if a.Is4() {
		return a.String()
	}
	p, err := a.WithZone("").Prefix(64)
	if err != nil {
		return client
	}
	return p.String()
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": meta.Version,
		"providers": map[string]bool{
			ProviderAPNs: s.opt.Senders[ProviderAPNs] != nil,
			ProviderFCM:  s.opt.Senders[ProviderFCM] != nil,
		},
	})
}
