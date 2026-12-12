package statuspage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	apiPrefix  = "/api/v1/public/status/"
	pagePrefix = "/status/"

	viewTTL          = 30 * time.Second
	publicRateLimit  = 60
	publicRateWindow = time.Minute

	// errorRetryEvery spaces retries of a failing domain-table load and
	// repeated error log lines.
	errorRetryEvery = time.Second

	slugMetaName = "ovp-status-slug"
	// Same policy the panel sends (phase 1 spec, section 10).
	shellCSP = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'"
	// A badge is a standalone SVG: it loads nothing and runs nothing,
	// even when opened directly.
	badgeCSP = "default-src 'none'; style-src 'unsafe-inline'"
)

type PublicOptions struct {
	Store *store.Store
	Clock clock.Clock
	// WebFS is the root of the built web panel (the directory holding
	// index.html). nil disables the page shell and static assets.
	WebFS fs.FS
	// ClientIP returns the address rate limiting is keyed on. nil uses
	// api.ClientIP: RemoteAddr as rewritten by ovp-hub's realIP
	// middleware, which must therefore stay outside Wrap.
	ClientIP func(*http.Request) string
	// Online reports whether a device's agent is connected
	// (ingest.Hub.Online). nil decides on last_seen alone.
	Online func(deviceID int64) bool
}

type cachedView struct {
	view *PublicView
	body []byte
	at   time.Time
}

// flight is one view build that concurrent requests for the same slug
// wait for instead of building again.
type flight struct {
	done    chan struct{} // closed when c and err are set
	waiters int           // guarded by Public.mu; read by tests
	c       *cachedView
	err     error
}

// domainTable maps a normalised host (hostOnly) to its status page.
type domainTable struct {
	byHost map[string]store.StatusDomain
	at     time.Time
}

// Public serves published status pages without authentication and
// isolates custom status page domains from the rest of the hub.
//
// It has two halves. RegisterRoutes adds the public JSON and badge routes
// to the API server. Wrap goes around the hub's root handler: it serves
// the page shell and keeps a custom domain from reaching anything but its
// own page.
type Public struct {
	st       *store.Store
	clk      clock.Clock
	opts     PublicOptions
	clientIP func(*http.Request) string
	limiter  *rateLimiter

	// log receives the hub's error logs; nil means slog.Default().
	log *slog.Logger

	// afterBuild, when set (tests only), runs when a view has been built,
	// before it is cached.
	afterBuild func(slug string)

	mu      sync.Mutex
	gen     uint64 // bumped by Invalidate; a build from an older generation is not cached
	views   map[string]*cachedView
	flights map[string]*flight

	domMu       sync.Mutex // serialises reloads of domains and Invalidate
	domains     atomic.Pointer[domainTable]
	domFailedAt time.Time // last failed reload, zero after a success; guarded by domMu

	buildErrs errorLog
	shellErrs errorLog
}

// errorLog lets a repeating error through to the log at most once per
// errorRetryEvery and counts the ones it held back.
type errorLog struct {
	mu         sync.Mutex
	at         time.Time
	suppressed int
}

// allow reports whether to log now and how many were held back since the
// last line.
func (e *errorLog) allow(now time.Time) (bool, int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.at.IsZero() && now.Sub(e.at) < errorRetryEvery {
		e.suppressed++
		return false, 0
	}
	n := e.suppressed
	e.at, e.suppressed = now, 0
	return true, n
}

func NewPublic(o PublicOptions) *Public {
	ip := o.ClientIP
	if ip == nil {
		ip = api.ClientIP
	}
	return &Public{
		st: o.Store, clk: o.Clock, opts: o, clientIP: ip,
		limiter: newRateLimiter(o.Clock, publicRateLimit, publicRateWindow),
		views:   map[string]*cachedView{},
		flights: map[string]*flight{},
	}
}

// Invalidate drops every cached view and marks the cached domain table
// stale; the management routes call it after each change, possibly
// concurrently. A build already running is not cached when it ends. The
// domain table is kept rather than dropped, so that a failing reload
// leaves the last known custom domains isolated instead of opening them
// to the panel. It is safe to call on a nil *Public.
func (p *Public) Invalidate() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.gen++
	p.views = map[string]*cachedView{}
	p.flights = map[string]*flight{}
	p.mu.Unlock()
	// Waits for a reload in progress, so that it cannot store a table
	// read before the change. A zero "at" makes the next request reload,
	// and so does clearing the back-off: the change was just written, so
	// the store is likely reachable again.
	p.domMu.Lock()
	if t := p.domains.Load(); t != nil {
		p.domains.Store(&domainTable{byHost: t.byHost})
	}
	p.domFailedAt = time.Time{}
	p.domMu.Unlock()
}

// RegisterRoutes adds the public status API. The routes need no login, so
// they are registered with HandlePublic; their OpenAPI operations carry
// "security: []" and no x-min-role.
func (p *Public) RegisterRoutes(srv *api.Server) {
	srv.HandlePublic("GET "+apiPrefix+"{slug}", p.handleStatus)
	srv.HandlePublic("GET "+apiPrefix+"{slug}/badge/{file}", p.handleBadge)
}

// Wrap returns the handler that must go around everything the hub serves;
// only realIP may sit outside it, so that ClientIP sees the real client.
// A request whose Host is a bound status page domain reaches next only for
// the public API paths of that page. On every other host Wrap serves
// /status/<slug> and passes the rest on.
func (p *Public) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d, ok := p.domainFor(r.Context(), hostOnly(r.Host)); ok {
			p.serveCustomDomain(w, r, d, next)
			return
		}
		if slug, ok := strings.CutPrefix(r.URL.Path, pagePrefix); ok {
			p.servePage(w, r, slug)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// domainFor looks host up in the table of bound domains, reloading the
// table when it is older than viewTTL. Every hub request comes here, so
// the fresh path takes no lock.
func (p *Public) domainFor(ctx context.Context, host string) (store.StatusDomain, bool) {
	t := p.domains.Load()
	if t == nil || p.clk.Now().Sub(t.at) >= viewTTL {
		t = p.loadDomains(ctx)
	}
	if t == nil || host == "" {
		return store.StatusDomain{}, false
	}
	d, ok := t.byHost[host]
	return d, ok
}

// loadDomains reloads the domain table unless another request just did.
// When the store fails it keeps the previous table, stale or not, so the
// last known domains stay isolated; only before the first successful load
// is no host treated as a custom domain (see PrimeDomains). A failed load
// is retried at most once per errorRetryEvery, and while another request
// reloads, requests that have a table use it instead of waiting.
func (p *Public) loadDomains(ctx context.Context) *domainTable {
	if cur := p.domains.Load(); cur != nil {
		if !p.domMu.TryLock() {
			return cur
		}
	} else {
		p.domMu.Lock()
	}
	defer p.domMu.Unlock()
	now := p.clk.Now()
	if t := p.domains.Load(); t != nil && now.Sub(t.at) < viewTTL {
		return t
	}
	if !p.domFailedAt.IsZero() && now.Sub(p.domFailedAt) < errorRetryEvery {
		return p.domains.Load()
	}
	t, err := p.reloadDomainsLocked(ctx, now)
	if err != nil {
		p.domFailedAt = now
		p.logger().Error("statuspage: load custom domains", "err", err)
		return p.domains.Load()
	}
	return t
}

// PrimeDomains loads the custom domain table. Until a load succeeds no
// host is treated as a custom domain, so the hub should call it once
// before it starts listening.
func (p *Public) PrimeDomains(ctx context.Context) error {
	p.domMu.Lock()
	defer p.domMu.Unlock()
	_, err := p.reloadDomainsLocked(ctx, p.clk.Now())
	return err
}

// reloadDomainsLocked reads the domain table from the store and stores it
// on success. p.domMu must be held.
func (p *Public) reloadDomainsLocked(ctx context.Context, now time.Time) (*domainTable, error) {
	list, err := p.st.ListStatusDomains(context.WithoutCancel(ctx))
	if err != nil {
		return nil, err
	}
	t := &domainTable{byHost: make(map[string]store.StatusDomain, len(list)), at: now}
	for _, d := range list {
		t.byHost[hostOnly(d.Domain)] = d
	}
	p.domains.Store(t)
	p.domFailedAt = time.Time{}
	return t, nil
}

// serveCustomDomain answers a request for a bound domain: the page
// itself and static assets are served here, the page's own public API
// paths are handed to next. Everything else is 404, and so is everything
// while the page is not published.
//
// Only unescaped paths are accepted. Wrap decides on the decoded path but
// the hub's muxes route on the escaped one, so "/api%2Fv1%2F…" would
// otherwise pass as an API path and land on the web panel.
func (p *Public) serveCustomDomain(w http.ResponseWriter, r *http.Request, d store.StatusDomain, next http.Handler) {
	urlPath := r.URL.Path
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || !d.Published || r.URL.RawPath != "" {
		notFound404(w, r)
		return
	}
	switch {
	case urlPath == "/":
		p.servePage(w, r, d.Slug)
	case strings.HasPrefix(urlPath, pagePrefix):
		if strings.TrimPrefix(urlPath, pagePrefix) != d.Slug {
			notFound404(w, r)
			return
		}
		p.servePage(w, r, d.Slug)
	case strings.HasPrefix(urlPath, apiPrefix):
		if !ownAPIPath(strings.TrimPrefix(urlPath, apiPrefix), d.Slug) {
			notFound404(w, r)
			return
		}
		next.ServeHTTP(w, r)
	default:
		if !p.serveAsset(w, r) {
			notFound404(w, r)
		}
	}
}

// notFound404 answers 404 on a custom domain. API paths get the JSON body
// a missing page gets from the public routes, so it tells nothing apart.
func notFound404(w http.ResponseWriter, r *http.Request) {
	setSecurityHeaders(w.Header())
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writePageNotFound(w)
		return
	}
	http.NotFound(w, r)
}

// ownAPIPath reports whether rest, the path below apiPrefix, is exactly
// "<slug>" or "<slug>/badge/<index>.svg". Nothing else may pass a custom
// domain.
func ownAPIPath(rest, slug string) bool {
	if rest == slug {
		return true
	}
	file, ok := strings.CutPrefix(rest, slug+"/badge/")
	if !ok {
		return false
	}
	_, ok = badgeIndex(file)
	return ok
}

// view returns the cached public view of a published page, building it
// when the cache entry is missing or older than viewTTL; unknown slugs
// and drafts give errNotPublished, which is never cached. Concurrent
// requests for one slug share one build, and builds of different slugs
// run in parallel.
func (p *Public) view(ctx context.Context, slug string) (*cachedView, error) {
	if !slugRe.MatchString(slug) {
		return nil, errNotPublished
	}
	now := p.clk.Now()
	p.mu.Lock()
	if c, ok := p.views[slug]; ok && now.Sub(c.at) < viewTTL {
		p.mu.Unlock()
		return c, nil
	}
	if f, ok := p.flights[slug]; ok {
		f.waiters++
		p.mu.Unlock()
		select {
		case <-f.done:
			return f.c, f.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f := &flight{done: make(chan struct{})}
	p.flights[slug] = f
	gen := p.gen
	p.mu.Unlock()

	// Others may be waiting for this build: it must not end because
	// this request's client went away.
	f.c, f.err = p.build(context.WithoutCancel(ctx), slug, now)

	p.mu.Lock()
	if p.flights[slug] == f {
		delete(p.flights, slug)
	}
	if f.err == nil && p.gen == gen {
		p.views[slug] = f.c
	}
	p.mu.Unlock()
	close(f.done)
	return f.c, f.err
}

func (p *Public) build(ctx context.Context, slug string, now time.Time) (*cachedView, error) {
	page, err := p.st.StatusPageBySlug(ctx, slug)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errNotPublished
	}
	if err != nil {
		return nil, err
	}
	// buildView refuses drafts itself (errNotPublished).
	v, err := buildView(ctx, p.st, page, now, p.opts.Online)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if p.afterBuild != nil {
		p.afterBuild(slug)
	}
	return &cachedView{view: v, body: body, at: now}, nil
}

// lookup applies the rate limit and returns the cached view of the page
// named by the {slug} path value. When it returns false the error
// response has already been written.
func (p *Public) lookup(w http.ResponseWriter, r *http.Request) (*cachedView, bool) {
	if ok, retry := p.limiter.allow(p.clientIP(r)); !ok {
		w.Header().Set("Retry-After", strconv.FormatInt(retryAfterSeconds(retry), 10))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests, retry later")
		return nil, false
	}
	c, err := p.view(r.Context(), r.PathValue("slug"))
	if errors.Is(err, errNotPublished) {
		writePageNotFound(w)
		return nil, false
	}
	if err != nil {
		p.logBuildError(r, err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return nil, false
	}
	return c, true
}

// retryAfterSeconds is d in whole seconds, rounded up and at least 1.
func retryAfterSeconds(d time.Duration) int64 {
	return max(1, int64(math.Ceil(d.Seconds())))
}

// handleStatus serves GET /api/v1/public/status/{slug}.
func (p *Public) handleStatus(w http.ResponseWriter, r *http.Request) {
	c, ok := p.lookup(w, r)
	if !ok {
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=30")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(c.body)
}

// handleBadge serves GET /api/v1/public/status/{slug}/badge/{file}, where
// file is "<index>.svg" and index is a position in the built view's items
// (the JSON's items array), not in the stored ones.
func (p *Public) handleBadge(w http.ResponseWriter, r *http.Request) {
	c, ok := p.lookup(w, r)
	if !ok {
		return
	}
	idx, ok := badgeIndex(r.PathValue("file"))
	if !ok || idx >= len(c.view.Items) || c.view.Items[idx].Type == ItemHeading {
		writeError(w, http.StatusNotFound, "not_found", "badge not found")
		return
	}
	it := c.view.Items[idx]
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=30")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", badgeCSP)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(badgeSVG(it.Name, it.Status))
}

// badgeIndex parses "<digits>.svg" (at most four digits) with the index in
// canonical form: no leading zero, so that each badge has one file name.
func badgeIndex(file string) (int, bool) {
	name, ok := strings.CutSuffix(file, ".svg")
	if !ok || name == "" || len(name) > 4 || (len(name) > 1 && name[0] == '0') {
		return 0, false
	}
	for i := 0; i < len(name); i++ {
		if name[i] < '0' || name[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(name)
	return n, err == nil
}

// servePage returns the web panel's index.html with a meta tag naming
// the status page, so the single-page app renders only that page.
//
// The shell is not rate limited (A14-1): an unknown slug costs one
// indexed lookup (slugs are checked against slugRe first) and a known
// one is served from the view cache.
func (p *Public) servePage(w http.ResponseWriter, r *http.Request, slug string) {
	// Every answer, errors included, carries the security headers.
	h := w.Header()
	setSecurityHeaders(h)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	if _, err := p.view(r.Context(), slug); err != nil {
		if !errors.Is(err, errNotPublished) {
			p.logBuildError(r, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.NotFound(w, r)
		return
	}
	if p.opts.WebFS == nil {
		http.NotFound(w, r)
		return
	}
	index, err := fs.ReadFile(p.opts.WebFS, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// Without the meta tag the app would start as the full panel.
	if !bytes.Contains(index, []byte("</head>")) {
		// Every request would fail the same way: log at most once per
		// errorRetryEvery.
		if ok, suppressed := p.shellErrs.allow(p.clk.Now()); ok {
			p.logger().Error("statuspage: index.html of the web build has no </head>", "suppressed", suppressed)
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// slug matched slugRe in view(), so it needs no escaping.
	meta := `<meta name="` + slugMetaName + `" content="` + slug + `">`
	index = bytes.Replace(index, []byte("</head>"), []byte(meta+"</head>"), 1)

	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(index)
}

// serveAsset serves a non-HTML file of the web build and reports whether
// it did. HTML is excluded so the app shell is only reachable through
// servePage.
func (p *Public) serveAsset(w http.ResponseWriter, r *http.Request) bool {
	if p.opts.WebFS == nil {
		return false
	}
	// A ".." segment is refused here: http.ServeFileFS would answer 400.
	if slices.Contains(strings.Split(r.URL.Path, "/"), "..") {
		return false
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" || !fs.ValidPath(name) || strings.HasSuffix(name, ".html") {
		return false
	}
	info, err := fs.Stat(p.opts.WebFS, name)
	if err != nil || info.IsDir() {
		return false
	}
	setSecurityHeaders(w.Header())
	http.ServeFileFS(w, r, p.opts.WebFS, name)
	return true
}

// setSecurityHeaders sets the four security headers of the phase 1 spec
// (section 10) on responses that do not pass through api.Server.Handler.
func setSecurityHeaders(h http.Header) {
	h.Set("Content-Security-Policy", shellCSP)
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
}

// writePageNotFound is the one answer for a slug that does not exist and
// for a page that is not published.
func writePageNotFound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "not_found", "status page not found")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	api.WriteJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func (p *Public) logger() *slog.Logger {
	if p.log != nil {
		return p.log
	}
	return slog.Default()
}

// logBuildError logs a failed view build, at most once per
// errorRetryEvery; a build that fails for every request would otherwise
// write a line per request. Requests whose client went away are not
// logged.
func (p *Public) logBuildError(r *http.Request, err error) {
	if r.Context().Err() != nil {
		return
	}
	if ok, suppressed := p.buildErrs.allow(p.clk.Now()); ok {
		p.logger().Error("statuspage: build public view", "err", err, "suppressed", suppressed)
	}
}
