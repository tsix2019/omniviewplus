package api

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// clientIP returns the client address. ovp-hub wraps its root handler in a
// middleware that rewrites r.RemoteAddr according to trusted_proxies, so the
// host part of RemoteAddr already is the real client.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type forwardedHTTPSKey struct{}

// NoteForwardedProto is for the root middleware that applies
// trusted_proxies. Call it with the request as it arrived, before
// r.RemoteAddr is rewritten: when the direct peer is inside one of the
// trusted prefixes and sent "X-Forwarded-Proto: https", the returned request
// carries a mark that IsHTTPS reads. Otherwise r is returned unchanged.
func NoteForwardedProto(r *http.Request, trusted []netip.Prefix) *http.Request {
	if !strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return r
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return r
	}
	peer = peer.Unmap()
	for _, p := range trusted {
		if p.Contains(peer) {
			return r.WithContext(context.WithValue(r.Context(), forwardedHTTPSKey{}, true))
		}
	}
	return r
}

// IsHTTPS reports whether the client reached the hub over TLS: directly, or
// through a trusted reverse proxy that said so (see NoteForwardedProto). The
// X-Forwarded-Proto header itself is never consulted here, so a client that
// is not a trusted proxy cannot influence the answer.
func IsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	forwarded, _ := r.Context().Value(forwardedHTTPSKey{}).(bool)
	return forwarded
}

// sameOrigin implements the CSRF rule: Origin (or, without it, Referer) must
// name the host the request was sent to, or the host of public_url.
func (s *Server) sameOrigin(r *http.Request) bool {
	src := r.Header.Get("Origin")
	if src == "" {
		src = r.Header.Get("Referer")
	}
	u, err := url.Parse(src)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if pub, err := url.Parse(s.publicURL()); err == nil && pub.Host != "" {
		return strings.EqualFold(u.Host, pub.Host)
	}
	return false
}
