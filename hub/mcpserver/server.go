package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ratelimit"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

const (
	maxBodyBytes = 256 << 10
	// maxAuditParams caps the serialized tool arguments kept in the audit
	// log (preflight C5): longer ones are stored cut, as a string, with
	// "truncated": true.
	maxAuditParams = 1024

	extraUsername = "ovp_username"
	extraToken    = "ovp_token"
	extraIP       = "ovp_ip"
)

const instructions = `Read-only access to an OmniViewPlus monitoring hub.
Start with list_devices; refer to a device by its ID or exact name.
Percentages are 0-100, rates are bytes per second, times are UTC (RFC 3339).
Use list_metrics to see which metrics and labels a device has before query_metric.
Nothing can be changed through this server.`

// AttentionItem mirrors attention.Item, so that this package does not depend
// on hub/attention.
type AttentionItem struct {
	Kind     string   `json:"kind"`
	Severity string   `json:"severity"`
	DeviceID *int64   `json:"device_id"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Value    *float64 `json:"value"`
	Link     string   `json:"link"`
}

// AttentionFunc returns the needs-attention list.
type AttentionFunc func(ctx context.Context) (items []AttentionItem, generatedAtMS int64, err error)

type Deps struct {
	Store     *store.Store
	Auth      *auth.Service
	Online    func(deviceID int64) bool
	Attention AttentionFunc // nil: get_attention reports that the list is unavailable
	Clock     clock.Clock
	PublicURL string
	Logger    *slog.Logger
}

// Server is the read-only MCP endpoint: seven tools over the hub's store.
type Server struct {
	d       Deps
	mcp     *mcp.Server
	limiter *ratelimit.Window
}

func New(d Deps) *Server {
	if d.Clock == nil {
		d.Clock = clock.Real()
	}
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	if d.Online == nil {
		d.Online = func(int64) bool { return false }
	}
	s := &Server{d: d, limiter: newCallLimiter(d.Clock)}
	s.mcp = mcp.NewServer(
		&mcp.Implementation{Name: "omniviewplus", Title: "OmniViewPlus", Version: meta.Version},
		&mcp.ServerOptions{
			Instructions: instructions,
			Logger:       s.sdkLogger(),
			// Explicit, so that tools are not advertised as listChanged, as
			// the SDK would infer from registered tools: the list never
			// changes. A subscriptions/listen request then agrees to no
			// notifications and ends at once, instead of holding an event
			// stream open outside the call budget and past token revocation.
			// Logging is what the SDK offers by default.
			Capabilities: &mcp.ServerCapabilities{
				Logging: &mcp.LoggingCapabilities{},
				Tools:   &mcp.ToolCapabilities{},
			},
		},
	)
	s.registerTools()
	return s
}

// MCP exposes the protocol server for in-process tests.
func (s *Server) MCP() *mcp.Server { return s.mcp }

// Handler serves /mcp: on/off gate, Origin check, bearer token, then the
// stateless Streamable HTTP transport.
func (s *Server) Handler() http.Handler {
	stream := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.mcp }, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		Logger:       s.sdkLogger(),
		// The hub often sits behind a reverse proxy on 127.0.0.1, where the
		// SDK's DNS-rebinding guard would refuse every request. Requests
		// need a bearer token and foreign Origins are refused below, which
		// covers what the guard protects against.
		DisableLocalhostProtection: true,
		MaxRequestBodyBytes:        maxBodyBytes,
	})
	authed := mcpauth.RequireBearerToken(s.verify, &mcpauth.RequireBearerTokenOptions{
		Scopes:                 []string{"read"},
		AllowMissingExpiration: true, // API tokens may never expire; verify checks expiry
	})(stream)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		on, err := Enabled(r.Context(), s.d.Store)
		if err != nil {
			s.d.Logger.Error("mcp: read setting", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		if !on {
			writeError(w, http.StatusNotFound, "mcp_disabled", "the MCP server is disabled; an admin can enable it in the system settings")
			return
		}
		if !s.originAllowed(r) {
			writeError(w, http.StatusForbidden, "forbidden_origin", "requests from other web sites are not accepted")
			return
		}
		if r.Method == http.MethodPost && !refuseBatch(w, r) {
			return
		}
		authed.ServeHTTP(w, r)
	})
}

// refuseBatch caps r's body at maxBodyBytes and refuses JSON-RPC batches
// (a body whose first non-space byte is "["). Protocol versions from
// 2025-06-18 on have no batches, but the SDK still takes them from clients
// that send no Mcp-Protocol-Version header, with no limit on their length,
// and only tool calls count against the call budget. It reports whether
// the request may go on; otherwise it has written the error response.
func refuseBatch(w http.ResponseWriter, r *http.Request) bool {
	body := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	br := bufio.NewReader(body)
	for {
		b, err := br.ReadByte()
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("request body exceeds %d bytes", maxBodyBytes))
			return false
		case errors.Is(err, io.EOF):
			// Empty: the transport answers it.
		case err != nil:
			writeError(w, http.StatusBadRequest, "bad_request", "cannot read the request body")
			return false
		case b == ' ' || b == '\t' || b == '\r' || b == '\n':
			continue // JSON allows leading white space; dropping it changes nothing
		case b == '[':
			writeError(w, http.StatusBadRequest, "bad_request", "JSON-RPC batches are not supported: send one request per POST")
			return false
		default:
			_ = br.UnreadByte()
		}
		r.Body = struct {
			io.Reader
			io.Closer
		}{br, body}
		return true
	}
}

// sdkLogger is the logger handed to the SDK: warnings and errors only. On
// the stateless transport every request is a new session, and the SDK logs
// each one's bookkeeping at info.
func (s *Server) sdkLogger() *slog.Logger {
	return slog.New(warnAndUp{s.d.Logger.Handler()})
}

type warnAndUp struct{ slog.Handler }

func (h warnAndUp) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= slog.LevelWarn && h.Handler.Enabled(ctx, l)
}

func (h warnAndUp) WithAttrs(as []slog.Attr) slog.Handler { return warnAndUp{h.Handler.WithAttrs(as)} }

func (h warnAndUp) WithGroup(name string) slog.Handler { return warnAndUp{h.Handler.WithGroup(name)} }

func writeError(w http.ResponseWriter, status int, code, message string) {
	api.WriteJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// originAllowed: native clients send no Origin; a browser must be on this
// hub's own site.
func (s *Server) originAllowed(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if p, err := url.Parse(s.d.PublicURL); err == nil && p.Host != "" && strings.EqualFold(u.Host, p.Host) {
		return true
	}
	return false
}

// verify checks a personal API token (ovp_pat_). Both scopes are accepted:
// every tool is read-only. Phone (ovp_mob_) and widget (ovp_wgt_) tokens are
// refused even though AuthenticateToken resolves phone tokens (preflight
// A13, B11). The token's hash identifies it for the call budget.
func (s *Server) verify(ctx context.Context, token string, r *http.Request) (*mcpauth.TokenInfo, error) {
	if !strings.HasPrefix(token, ingest.PrefixAPI) {
		return nil, fmt.Errorf("%w: only personal API tokens (ovp_pat_) are accepted", mcpauth.ErrInvalidToken)
	}
	a, err := s.d.Auth.AuthenticateToken(ctx, token)
	if errors.Is(err, auth.ErrUnauthenticated) {
		return nil, fmt.Errorf("%w: unknown, expired or revoked API token", mcpauth.ErrInvalidToken)
	}
	if err != nil {
		// The middleware writes the error text into the response: keep
		// database details in the log.
		s.d.Logger.Error("mcp: authenticate token", "err", err)
		return nil, errors.New("internal error")
	}
	if a.User != nil && a.User.MustChangePassword {
		return nil, fmt.Errorf("%w: the user must change the password in the web panel first", mcpauth.ErrInvalidToken)
	}
	scopes := []string{"read"}
	if !a.Principal.ReadOnly {
		scopes = append(scopes, "write")
	}
	return &mcpauth.TokenInfo{
		Scopes: scopes,
		UserID: strconv.FormatInt(a.Principal.UserID, 10),
		Extra: map[string]any{
			extraUsername: a.Principal.Username,
			extraToken:    ingest.HashToken(token),
			extraIP:       api.ClientIP(r),
		},
	}, nil
}

type caller struct {
	userID   int64
	username string
	tokenKey string
	ip       string
}

func callerOf(req *mcp.CallToolRequest) (caller, bool) {
	if req == nil || req.Extra == nil || req.Extra.TokenInfo == nil {
		return caller{}, false
	}
	ti := req.Extra.TokenInfo
	id, err := strconv.ParseInt(ti.UserID, 10, 64)
	if err != nil {
		return caller{}, false
	}
	c := caller{userID: id}
	c.username, _ = ti.Extra[extraUsername].(string)
	c.tokenKey, _ = ti.Extra[extraToken].(string)
	c.ip, _ = ti.Extra[extraIP].(string)
	if c.tokenKey == "" {
		return caller{}, false
	}
	return c, true
}

// auditDetail is the audit log detail of a tool call: the tool and its
// arguments, cut to maxAuditParams bytes.
func auditDetail(tool string, params any) string {
	detail := map[string]any{"tool": tool}
	raw, err := json.Marshal(params)
	switch {
	case err != nil:
		detail["params"] = map[string]any{}
	case len(raw) > maxAuditParams:
		detail["params"] = strings.ToValidUTF8(string(raw[:maxAuditParams]), "")
		detail["truncated"] = true
	default:
		detail["params"] = json.RawMessage(raw)
	}
	out, err := json.Marshal(detail)
	if err != nil {
		return "{}"
	}
	return string(out)
}

func (s *Server) audit(ctx context.Context, c caller, tool string, params any) {
	uid := c.userID
	// The call goes ahead: a client that disconnects now must not drop the
	// entry (preflight A18).
	err := s.d.Store.AppendAudit(context.WithoutCancel(ctx), store.AuditEntry{
		At:       s.d.Clock.Now().UnixMilli(),
		UserID:   &uid,
		Username: c.username,
		IP:       c.ip,
		Action:   "mcp.call",
		Target:   "mcp:" + tool,
		Detail:   auditDetail(tool, params),
	})
	if err != nil {
		s.d.Logger.Error("mcp: write audit log", "tool", tool, "err", err)
	}
}

// addTool registers a read-only tool behind the call budget and the audit
// log. Only calls that came through the HTTP layer, with a verified token,
// run; the budget is keyed by the token's hash.
func addTool[In, Out any](s *Server, t *mcp.Tool, h func(ctx context.Context, in In) (Out, error)) {
	no := false
	t.Annotations = &mcp.ToolAnnotations{
		Title:           t.Title,
		ReadOnlyHint:    true,
		IdempotentHint:  true,
		DestructiveHint: &no,
		OpenWorldHint:   &no,
	}
	name := t.Name
	mcp.AddTool(s.mcp, t, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var zero Out
		c, ok := callerOf(req)
		if !ok {
			return nil, zero, errors.New("not authenticated: connect over HTTP with an OmniViewPlus API token")
		}
		if ok, _ := s.limiter.Allow(c.tokenKey); !ok {
			return nil, zero, fmt.Errorf("rate limit: at most %d tool calls per minute per API token; wait a minute and try again", CallsPerMinute)
		}
		s.audit(ctx, c, name, in)
		out, err := h(ctx, in)
		if err != nil {
			var ue *userError
			if errors.As(err, &ue) {
				return nil, zero, ue
			}
			s.d.Logger.Error("mcp: tool failed", "tool", name, "err", err)
			return nil, zero, errors.New("internal error")
		}
		return nil, out, nil
	})
}
