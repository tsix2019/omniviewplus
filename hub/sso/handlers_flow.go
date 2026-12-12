package sso

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
)

var errProviderUnreachable = errors.New("sso: identity provider unreachable")

const (
	// maxSubject is the longest sub accepted (OpenID Connect Core 1.0 §2:
	// at most 255 ASCII characters).
	maxSubject = 255
	// maxReturnPath caps the local path /start may be asked to return to.
	maxReturnPath = 1024
	// maxIssuedAtSkew is how far in the future an ID token's iat may lie.
	// go-oidc checks exp without leeway and nbf with five minutes; iat it
	// leaves alone, so a token minted by a provider whose clock runs far
	// ahead is refused here.
	maxIssuedAtSkew = 5 * time.Minute
	// maxLoggedCause caps the failure cause written to the log; it may
	// echo text from the browser's query string or the provider.
	maxLoggedCause = 256
)

var errRateLimited = &httpError{Status: http.StatusTooManyRequests, Code: "rate_limited",
	Message: "too many sign-in attempts, retry later"}

// subjectKey is the value stored in users.oidc_subject (decision D21): the
// issuer from the validated settings, a space, and the token's sub. The
// issuer cannot contain spaces (checkIssuer). go-oidc has already checked
// that the token's iss equals this issuer; the key is still built from the
// settings, never from token text.
func subjectKey(issuer, sub string) string { return issuer + " " + sub }

// enabledSettings loads the settings, or returns errDisabled while OIDC is
// off or public_url is not configured.
func (s *Service) enabledSettings(ctx context.Context) (Settings, error) {
	cfg, err := s.Load(ctx)
	if err != nil {
		return Settings{}, err
	}
	if !cfg.Enabled || s.opt.PublicURL == "" {
		return Settings{}, errDisabled
	}
	return cfg, nil
}

// begin starts an authorization-code flow: it sets the flow cookie on w and returns
// the provider URL the browser must visit. linkUser != 0 starts an account-link flow.
// It returns errDisabled while OIDC is off and an error wrapping
// errProviderUnreachable when discovery fails.
func (s *Service) begin(w http.ResponseWriter, r *http.Request, linkUser int64) (string, error) {
	cfg, err := s.enabledSettings(r.Context())
	if err != nil {
		return "", err
	}
	return s.beginWith(w, r, cfg, flowState{LinkUser: linkUser})
}

// beginWith is begin with the settings loaded; from carries LinkUser and Return.
func (s *Service) beginWith(w http.ResponseWriter, r *http.Request, cfg Settings, from flowState) (string, error) {
	p, err := s.provider(r.Context(), cfg.Issuer)
	if err != nil {
		return "", fmt.Errorf("%w: %v", errProviderUnreachable, err)
	}
	flow, err := s.newFlow(from.LinkUser)
	if err != nil {
		return "", err
	}
	flow.Return = from.Return
	if err := s.setFlowCookie(w, r, flow); err != nil {
		return "", err
	}
	return s.oauthConfig(cfg, p).AuthCodeURL(flow.State,
		oidc.Nonce(flow.Nonce),
		oauth2.S256ChallengeOption(flow.Verifier)), nil
}

// localReturnPath accepts the path the panel wants to show after sign-in
// (its ?redirect=) only when it is a path on this hub: it starts with one
// "/", has no backslash, no control or space characters, no scheme or
// host, is not an API path, and its decoded path is already clean: no "."
// or ".." segment (raw or percent-encoded, which url.Parse decodes), no
// empty segment and no trailing slash, so it cannot be resolved into an
// API path afterwards. Anything else gives "" (the dashboard).
// The browser is later sent to public_url + this path, which keeps it on
// the hub's origin whatever the path says.
func localReturnPath(p string) string {
	if p == "" || len(p) > maxReturnPath || !strings.HasPrefix(p, "/") ||
		strings.HasPrefix(p, "//") || strings.ContainsRune(p, '\\') ||
		strings.ContainsFunc(p, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return ""
	}
	u, err := url.Parse(p)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" ||
		!strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") ||
		u.Path == "/api" || strings.HasPrefix(u.Path, "/api/") ||
		path.Clean(u.Path) != u.Path {
		return ""
	}
	return p
}

// actor is the user a failure is attributed to in the audit log, once known.
type actor struct {
	id   int64
	name string
}

// redirect sends the browser to a page of the panel.
func (s *Service) redirect(w http.ResponseWriter, r *http.Request, pathAndQuery string) {
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.opt.PublicURL+pathAndQuery, http.StatusFound)
}

// fail ends a browser flow whose cookie has opened: it records the reason in
// the audit log (as who, when known) and sends the browser back to the
// panel page that shows it. The redirect carries only the code; the
// detailed cause goes to the log, cleaned and capped, never to the browser.
func (s *Service) fail(w http.ResponseWriter, r *http.Request, page, code string, cause error, who *actor) error {
	slog.Warn("oidc sign-in failed", "reason", code, "err", cleanCause(cause))
	detail := map[string]any{"reason": code}
	if who != nil {
		s.srv.AuditAs(r, &who.id, who.name, "login.oidc_fail", userTarget(who.id), detail)
	} else {
		s.srv.AuditAs(r, nil, "", "login.oidc_fail", "oidc", detail)
	}
	s.redirect(w, r, page+"?oidc_error="+code)
	return nil
}

// failAnon ends a flow that has no usable flow cookie. Anyone can send such
// a request, so it is not audited (A5-2); the log line is throttled.
func (s *Service) failAnon(w http.ResponseWriter, r *http.Request, code string, cause error) error {
	if ok, dropped := s.anonLog.allow(s.opt.Clock.Now(), anonLogEvery); ok {
		slog.Warn("oidc callback without a usable flow cookie", "reason", code, "err", cleanCause(cause),
			"client", api.ClientIP(r), "suppressed", dropped)
	}
	s.redirect(w, r, "/login?oidc_error="+code)
	return nil
}

// refuse answers a navigation to /start or /callback that the hub will not
// serve: over the per-client limit (rate_limited, Retry-After already set by
// limit) or while OIDC is off (oidc_disabled). Both routes are top-level
// browser navigations, so the browser goes back to the login page with the
// code instead of seeing JSON (D29). Anyone can send these requests, so,
// like failAnon, nothing is audited; nothing is logged either, so a flood
// costs no log lines. Other errors are returned unchanged.
func (s *Service) refuse(w http.ResponseWriter, r *http.Request, err error) error {
	for _, refused := range []*httpError{errRateLimited, errDisabled} {
		if errors.Is(err, refused) {
			s.redirect(w, r, "/login?oidc_error="+refused.Code)
			return nil
		}
	}
	return err
}

func cleanCause(err error) string {
	if err == nil {
		return ""
	}
	return display.Clean(err.Error(), maxLoggedCause)
}

func userTarget(id int64) string { return "user:" + strconv.FormatInt(id, 10) }

// limit applies the per-client limit of the two flow routes.
func (s *Service) limit(w http.ResponseWriter, r *http.Request) error {
	if s.limiter == nil {
		return nil
	}
	if ok, retry := s.limiter.allow(api.ClientIP(r)); !ok {
		secs := int((retry + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.Itoa(max(secs, 1)))
		return errRateLimited
	}
	return nil
}

// GET /api/v1/auth/oidc/start (public)
func (s *Service) handleStart(w http.ResponseWriter, r *http.Request) error {
	// The limit comes first, so a throttled request costs no settings read.
	if err := s.limit(w, r); err != nil {
		return s.refuse(w, r, err)
	}
	cfg, err := s.enabledSettings(r.Context())
	if err != nil {
		return s.refuse(w, r, err)
	}
	authURL, err := s.beginWith(w, r, cfg, flowState{Return: localReturnPath(r.URL.Query().Get("redirect"))})
	if errors.Is(err, errProviderUnreachable) {
		// Anonymous: logged (throttled), not audited.
		return s.failAnon(w, r, "provider_error", err)
	}
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, authURL, http.StatusFound)
	return nil
}

// GET /api/v1/auth/oidc/callback (public)
//
// The checks, in order: the flow cookie opens and has not been used (else
// flow_expired, not audited); state matches in constant time (before the
// provider's error is read); for a link flow, the browser's session is the
// linking user's (D24); the code is exchanged with the PKCE verifier; the
// ID token's signature, iss, aud and exp are verified by go-oidc against
// the injected clock; the nonce, azp, iat and sub are checked here.
func (s *Service) handleCallback(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if err := s.limit(w, r); err != nil {
		return s.refuse(w, r, err)
	}
	cfg, err := s.enabledSettings(ctx)
	if err != nil {
		return s.refuse(w, r, err)
	}

	ck, err := r.Cookie(flowCookieName)
	if err != nil {
		return s.failAnon(w, r, "flow_expired", err)
	}
	s.clearFlowCookie(w, r) // one attempt per cookie, whatever the outcome
	flow, err := s.openFlow(ck.Value)
	if err != nil {
		return s.failAnon(w, r, "flow_expired", err)
	}
	switch s.used.consume(flow.State, flow.ExpMS, s.opt.Clock.Now().UnixMilli()) {
	case flowReplayed:
		return s.failAnon(w, r, "flow_expired", errors.New("flow cookie used before"))
	case flowLedgerFull:
		return s.failAnon(w, r, "flow_expired", errors.New("too many sign-ins in progress"))
	}

	page := "/login"
	if flow.LinkUser != 0 {
		page = "/account"
	}
	q := r.URL.Query()
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(flow.State)) != 1 {
		return s.fail(w, r, page, "state_mismatch", nil, nil)
	}
	var linker *actor
	if flow.LinkUser != 0 {
		// D24: the account-link callback must come from the browser that
		// holds the session of the user who started the link.
		uid, ok := s.srv.SessionUserID(r)
		if !ok || uid != flow.LinkUser {
			return s.fail(w, r, page, "not_authorized", errors.New("link callback without the linking user's session"), nil)
		}
		u, err := s.opt.Store.OIDCUserByID(ctx, uid)
		if err != nil {
			return s.fail(w, r, page, "not_authorized", err, nil)
		}
		linker = &actor{id: u.ID, name: u.Username}
	}
	if e := q.Get("error"); e != "" {
		return s.fail(w, r, page, "provider_error", fmt.Errorf("%s: %s", e, q.Get("error_description")), linker)
	}
	code := q.Get("code")
	if code == "" {
		return s.fail(w, r, page, "provider_error", errors.New("callback without code"), linker)
	}

	p, err := s.provider(ctx, cfg.Issuer)
	if err != nil {
		return s.fail(w, r, page, "provider_error", err, linker)
	}
	// oidc.ClientContext makes the token exchange use our client.
	cctx := oidc.ClientContext(ctx, s.opt.HTTPClient)
	tok, err := s.oauthConfig(cfg, p).Exchange(cctx, code, oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		return s.fail(w, r, page, "provider_error", err, linker)
	}
	rawID, _ := tok.Extra("id_token").(string)
	if rawID == "" {
		return s.fail(w, r, page, "invalid_token", errors.New("token response without id_token"), linker)
	}
	idt, err := p.Verifier(&oidc.Config{ClientID: cfg.ClientID, Now: s.opt.Clock.Now}).Verify(cctx, rawID)
	if err != nil {
		return s.fail(w, r, page, "invalid_token", err, linker)
	}
	// go-oidc does not compare the nonce; that is the caller's job.
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(flow.Nonce)) != 1 {
		return s.fail(w, r, page, "nonce_mismatch", nil, linker)
	}
	var claims map[string]any
	if err := idt.Claims(&claims); err != nil {
		return s.fail(w, r, page, "invalid_token", err, linker)
	}
	if err := s.checkToken(idt, claims, cfg.ClientID); err != nil {
		return s.fail(w, r, page, "invalid_token", err, linker)
	}

	key := subjectKey(cfg.Issuer, idt.Subject)
	if linker != nil {
		return s.finishLink(w, r, *linker, key)
	}
	return s.finishLogin(w, r, cfg, key, claims, flow.Return)
}

// checkToken adds the checks go-oidc leaves to the caller: a usable sub, an
// authorized party when the token names several audiences (OpenID Connect
// Core 1.0 §3.1.3.7), and an iat that is not in the future. Its errors
// never contain claim values.
func (s *Service) checkToken(idt *oidc.IDToken, claims map[string]any, clientID string) error {
	sub := idt.Subject
	if sub == "" || len(sub) > maxSubject ||
		strings.ContainsFunc(sub, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return errors.New("unusable sub claim")
	}
	if azp, present := claims["azp"]; present || len(idt.Audience) > 1 {
		if v, _ := azp.(string); v != clientID {
			return errors.New("azp claim does not name this client")
		}
	}
	if !idt.IssuedAt.IsZero() && idt.IssuedAt.After(s.opt.Clock.Now().Add(maxIssuedAtSkew)) {
		return errors.New("iat claim is in the future")
	}
	return nil
}

// finishLogin signs the user of subject in. Decisions:
//   - D21: subject is the issuer-scoped key, so an account at another
//     issuer with the same sub is a different identity.
//   - D23: with role_claim set, the role is re-synced at every sign-in to
//     the mapped role or default_role (SyncOIDCRole keeps the last enabled
//     admin); default_role "none" refuses sign-in and creation when no
//     mapped value matches. Without role_claim an existing user keeps the
//     role and a new user gets default_role.
//   - D25: local TOTP is not asked for; the identity provider is
//     responsible for the second factor.
//   - Failed OIDC attempts do not count toward the password lockout: they
//     are not password guesses (the provider throttles its own sign-in),
//     and the flow routes have their own per-client limit. Likewise a user
//     name locked by password guessing can still sign in through the
//     provider (watch N7).
//   - email_verified and email are never used to find or link an account;
//     only the subject key is.
func (s *Service) finishLogin(w http.ResponseWriter, r *http.Request, cfg Settings, subject string, claims map[string]any, returnPath string) error {
	ctx := r.Context()
	syncRole := cfg.RoleClaim != ""
	role := cfg.DefaultRole
	if mapped, ok := roleFromClaims(claims, cfg.RoleClaim, cfg.RoleMap); ok {
		role = mapped
	}

	u, err := s.opt.Store.UserByOIDCSubject(ctx, subject)
	if errors.Is(err, store.ErrNotFound) {
		switch {
		case !cfg.AutoCreate:
			return s.fail(w, r, "/login", "not_authorized", errors.New("no user is linked to this identity"), nil)
		case role == roleNone:
			return s.fail(w, r, "/login", "not_authorized", errors.New("no role_map entry matches and default_role is none"), nil)
		}
		u, err = s.opt.Store.CreateOIDCUser(ctx, usernameFromClaims(claims, subject), role, subject, s.opt.Clock.Now().UnixMilli())
		switch {
		case errors.Is(err, store.ErrSubjectInUse):
			// A concurrent sign-in of the same identity created it first.
			u, err = s.opt.Store.UserByOIDCSubject(ctx, subject)
		case err == nil:
			s.srv.AuditAs(r, &u.ID, u.Username, "user.oidc_create", userTarget(u.ID), map[string]any{"role": u.Role})
		}
	}
	if err != nil {
		return err
	}
	who := &actor{id: u.ID, name: u.Username}
	if u.Disabled {
		return s.fail(w, r, "/login", "account_disabled", errors.New("the linked user is disabled"), who)
	}
	if syncRole {
		if role == roleNone {
			return s.fail(w, r, "/login", "not_authorized", errors.New("no role_map entry matches and default_role is none"), who)
		}
		if role != u.Role {
			changed, err := s.opt.Store.SyncOIDCRole(ctx, u.ID, role)
			switch {
			case errors.Is(err, store.ErrNotFound):
				return s.fail(w, r, "/login", "not_authorized", err, who)
			case err != nil:
				return err
			case changed:
				s.srv.AuditAs(r, &u.ID, u.Username, "user.oidc_role", userTarget(u.ID), map[string]any{"from": u.Role, "to": role})
			default:
				slog.Info("oidc role sync kept the last enabled administrator", "user", u.Username, "mapped", role)
			}
		}
	}

	// (*api.Server).StartSession (spec 19.3) mints a new random session id
	// (no fixation), sets the ovp_session cookie (Secure per api.IsHTTPS)
	// and audits login.success. login.oidc additionally records the method.
	if err := s.opt.StartSession(w, r, u.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return s.fail(w, r, "/login", "not_authorized", err, nil)
		}
		return err
	}
	s.srv.AuditAs(r, &u.ID, u.Username, "login.oidc", userTarget(u.ID), nil)
	if returnPath == "" {
		returnPath = "/"
	}
	s.redirect(w, r, returnPath)
	return nil
}

// finishLink attaches subject to the user who started the link flow. The
// callback has already checked that the browser holds that user's session.
func (s *Service) finishLink(w http.ResponseWriter, r *http.Request, who actor, subject string) error {
	err := s.opt.Store.LinkOIDCSubject(r.Context(), who.id, subject)
	switch {
	case errors.Is(err, store.ErrSubjectInUse):
		return s.fail(w, r, "/account", "subject_in_use", err, &who)
	case errors.Is(err, store.ErrNotFound):
		return s.fail(w, r, "/account", "not_authorized", err, &who)
	case err != nil:
		return err
	}
	s.srv.AuditAs(r, &who.id, who.name, "user.oidc_link", userTarget(who.id), nil)
	s.redirect(w, r, "/account?oidc_linked=1")
	return nil
}
