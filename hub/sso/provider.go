package sso

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// providerRetryAfter is how long a failed discovery is remembered: while
// the provider is down, sign-ins fail at once instead of each waiting for
// the HTTP timeout (A5-2). Saving the settings clears it.
const providerRetryAfter = 30 * time.Second

// provCall is one discovery in flight; callers for the same issuer and
// settings generation wait for it instead of starting their own.
type provCall struct {
	issuer string
	gen    uint64
	done   chan struct{}
	p      *oidc.Provider
	err    error
}

// provider returns the discovered provider for issuer, fetching the discovery
// document on first use and again after the settings change. Discovery runs
// without provMu held; concurrent callers share one fetch, and a failure is
// remembered for providerRetryAfter.
func (s *Service) provider(ctx context.Context, issuer string) (*oidc.Provider, error) {
	gen := s.gen.Load()
	s.provMu.Lock()
	if s.prov != nil && s.provIssuer == issuer && s.provGen == gen {
		p := s.prov
		s.provMu.Unlock()
		return p, nil
	}
	if s.provErr != nil && s.provErrIssuer == issuer && s.provErrGen == gen && s.opt.Clock.Now().Before(s.provErrUntil) {
		err := s.provErr
		s.provMu.Unlock()
		return nil, err
	}
	call := s.provCall
	leader := call == nil || call.issuer != issuer || call.gen != gen
	if leader {
		call = &provCall{issuer: issuer, gen: gen, done: make(chan struct{})}
		s.provCall = call
	}
	s.provMu.Unlock()

	if leader {
		s.discover(call)
	}
	select {
	case <-call.done:
		return call.p, call.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Service) discover(c *provCall) {
	// context.Background on purpose: the provider keeps this context for
	// later JWKS fetches, so it must not be tied to one request. The HTTP
	// client's timeout bounds every call.
	p, err := oidc.NewProvider(oidc.ClientContext(context.Background(), s.opt.HTTPClient), c.issuer)
	if err == nil {
		if err = checkProviderEndpoints(c.issuer, p); err != nil {
			p = nil
		}
	}
	s.provMu.Lock()
	if s.provCall == c {
		s.provCall = nil
	}
	if s.gen.Load() == c.gen {
		if err == nil {
			s.prov, s.provIssuer, s.provGen = p, c.issuer, c.gen
			s.provErr = nil
		} else {
			s.provErr, s.provErrIssuer, s.provErrGen = err, c.issuer, c.gen
			s.provErrUntil = s.opt.Clock.Now().Add(providerRetryAfter)
		}
	}
	s.provMu.Unlock()
	c.p, c.err = p, err
	close(c.done)
}

// checkProviderEndpoints applies the issuer rule (D22) to the endpoints the
// discovery document names: the browser is sent to the authorization
// endpoint, the client secret and the code go to the token endpoint, and
// the keys that sign ID tokens come from the JWKS URI.
func checkProviderEndpoints(issuer string, p *oidc.Provider) error {
	var doc struct {
		JWKS string `json:"jwks_uri"`
	}
	if err := p.Claims(&doc); err != nil {
		return err
	}
	ep := p.Endpoint()
	return checkEndpoints(issuer, ep.AuthURL, ep.TokenURL, doc.JWKS)
}

// checkEndpoints requires https for each endpoint. Plain http is accepted
// only on a loopback host, and only when the issuer itself is on a loopback
// host (a same-host test or development provider): a remote https issuer
// must not be able to point the token endpoint or the JWKS URI at
// http://127.0.0.1, where anything listening on the hub's host would get
// the code and the client secret or could serve signing keys.
func checkEndpoints(issuer, authURL, tokenURL, jwksURI string) error {
	iu, err := url.Parse(issuer)
	loopbackIssuer := err == nil && isLoopbackHost(iu.Hostname())
	for _, e := range []struct{ name, raw string }{
		{"authorization_endpoint", authURL},
		{"token_endpoint", tokenURL},
		{"jwks_uri", jwksURI},
	} {
		if err := checkEndpointURL(e.raw, loopbackIssuer); err != nil {
			return fmt.Errorf("sso: discovery %s: %w", e.name, err)
		}
	}
	return nil
}

func checkEndpointURL(raw string, allowLoopbackHTTP bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return errors.New("not an absolute URL")
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return nil
	case "http":
		if allowLoopbackHTTP && isLoopbackHost(u.Hostname()) {
			return nil
		}
	}
	return errors.New("must use https (http only on a loopback host, for a loopback issuer)")
}

func (s *Service) oauthConfig(cfg Settings, p *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Endpoint:     p.Endpoint(),
		RedirectURL:  s.redirectURL(),
		Scopes:       strings.Fields(cfg.Scopes),
	}
}
