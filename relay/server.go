package relay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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

var (
	errNotConfigured = errors.New("relay: provider not configured")
	errSenderPanic   = errors.New("relay: sender panicked")
)

// limitedLogEvery spaces the summary lines about messages refused by the
// address limit: anyone can send those, so they are counted, not logged
// one by one.
const limitedLogEvery = time.Second

// DefaultSendTimeout bounds the delivery of one request's messages. The
// hub's app channel waits longer than this for each request
// (hub/notify appPostTimeout), so it does not give up, and later retry,
// while the relay is still delivering.
const DefaultSendTimeout = 15 * time.Second

// Options configures a Server.
type Options struct {
	Senders        map[string]Sender // by provider; a missing provider answers provider_error
	Clock          clock.Clock
	Log            *slog.Logger   // nil discards
	TokenPerMinute int            // per push token, default 30
	IPPerMinute    int            // per client address (IPv6: per /64), default 600
	TrustedProxies []netip.Prefix // peers whose X-Forwarded-For is believed
	Workers        int            // concurrent sends per request, default 8
	SendTimeout    time.Duration  // per request, default DefaultSendTimeout; keep it below the hub's 20 s
}

// Server is the relay's HTTP API. It is unauthenticated and stateless
// (P4-d): rate limits per push token and per client address are its only
// protection.
type Server struct {
	opt    Options
	tokens *Limiter
	ips    *Limiter

	limitedMu      sync.Mutex
	limitedNext    time.Time // when the next summary line may be written
	limitedDropped int       // address-limited messages not yet in a line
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
		o.SendTimeout = DefaultSendTimeout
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
	err := dec.Decode(&req)
	if err == nil {
		// Nothing but white space may follow the first value. Reading on
		// also finds a body over the cap whose first value ends below it.
		if _, err = dec.Token(); errors.Is(err, io.EOF) {
			err = nil
		} else if err == nil {
			err = errors.New("data after the first JSON value")
		}
	}
	if err != nil {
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
	addrLimited := 0
	for i := range req.Messages {
		m := &req.Messages[i]
		// The address bucket goes first, before validation: malformed
		// messages spend it too, and a limited address costs the token's
		// bucket nothing. Address-limited messages are only counted, so an
		// anonymous client cannot make the relay write unbounded logs.
		if !s.ips.Allow(ip) {
			results[i] = ResultOf(ErrThrottled)
			addrLimited++
			continue
		}
		if err := m.Check(); err != nil {
			results[i] = s.finish(m, err, "invalid")
			continue
		}
		if !s.tokens.Allow(m.Provider + ":" + tokenKey(m.Token)) {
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
			defer func() {
				// net/http recovers only the handler goroutine: without
				// this a bad provider answer would end the process. The
				// panic value may hold anything and is not logged; its
				// type name (a fixed word) helps find the bug.
				if v := recover(); v != nil {
					results[i] = s.finish(m, errSenderPanic, "panic", "panic_type", fmt.Sprintf("%T", v))
				}
			}()
			results[i] = s.finish(m, sender.Send(ctx, m), "")
		}(i, m)
	}
	s.logAddrLimited(addrLimited)
	wg.Wait()
	writeJSON(w, http.StatusOK, Response{Results: results})
}

// logAddrLimited counts n messages refused by the address limit and writes
// at most one summary line per limitedLogEvery, carrying the count since
// the last line. It names neither the address nor any token.
func (s *Server) logAddrLimited(n int) {
	if n == 0 {
		return
	}
	now := s.opt.Clock.Now()
	s.limitedMu.Lock()
	s.limitedDropped += n
	if now.Before(s.limitedNext) {
		s.limitedMu.Unlock()
		return
	}
	count := s.limitedDropped
	s.limitedDropped = 0
	s.limitedNext = now.Add(limitedLogEvery)
	s.limitedMu.Unlock()
	s.opt.Log.Warn("push_limited", "reason", "address", "count", count)
}

func tokenKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// finish logs the outcome of one message and returns its result. Only fixed
// words, numbers and TokenTag reach the log: never the title, body, data,
// collapse key, the token itself or an underlying error's text (a transport
// error names the URL, which may carry the token). extra holds further
// attribute pairs of the same kind.
func (s *Server) finish(m *Message, err error, stage string, extra ...any) Result {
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
	attrs = append(attrs, extra...)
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
	// Join every header line: a proxy may append its own line rather than
	// extend the client's (as hub/config.ClientIP does).
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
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
