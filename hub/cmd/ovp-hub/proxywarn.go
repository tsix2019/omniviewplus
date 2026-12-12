package main

import (
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"

	"github.com/tsix2019/omniviewplus/hub/config"
)

// proxyStartupWarning returns the startup warning of D41 rule 1, or "".
// An https public_url served without a certificate means a reverse proxy
// terminates TLS in front of the hub; without trusted_proxies every client
// then has the proxy's address.
func proxyStartupWarning(cfg *config.Config) string {
	if strings.HasPrefix(cfg.PublicURL, "https://") && cfg.TLSCert == "" && len(cfg.TrustedProxies) == 0 {
		return "public_url is https but the hub serves plain http and trusts no proxy: set OVP_TRUSTED_PROXIES " +
			"to the address range of the reverse proxy, or every client looks like the proxy (shared login lockout and rate limits)"
	}
	return ""
}

// warnForwarded wraps next while no proxy is trusted: the first request
// that carries X-Forwarded-For or X-Forwarded-Proto logs one warning with
// the peer address (D41 rule 2). With trusted proxies it returns next.
// Any client can send the headers, so the warning is logged at most once
// per process and never stops the request.
func warnForwarded(next http.Handler, trusted []netip.Prefix, log *slog.Logger) http.Handler {
	if len(trusted) > 0 {
		return next
	}
	var once sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Forwarded-Proto") != "" {
			once.Do(func() {
				log.Warn("ovp-hub: a request carried X-Forwarded-* headers, which are ignored because no proxy is trusted. "+
					"If the hub runs behind a reverse proxy, set OVP_TRUSTED_PROXIES to its address range; "+
					"otherwise every client looks like the proxy (shared login lockout and rate limits). Logged once.",
					"peer", r.RemoteAddr)
			})
		}
		next.ServeHTTP(w, r)
	})
}
