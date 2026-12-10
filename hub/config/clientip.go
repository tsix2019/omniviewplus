package config

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ClientIP returns the address of the real client. X-Forwarded-For is only
// honoured when the direct peer is inside one of the trusted prefixes; the
// header is then walked right to left and the first untrusted hop wins.
func ClientIP(r *http.Request, trusted []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !isTrusted(peer, trusted) {
		return host
	}
	last := ""
	parts := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(parts) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
		if err != nil {
			break
		}
		a = a.Unmap()
		last = a.String()
		if !isTrusted(a, trusted) {
			return last
		}
	}
	if last != "" {
		return last
	}
	return host
}

func isTrusted(a netip.Addr, trusted []netip.Prefix) bool {
	a = a.Unmap()
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
