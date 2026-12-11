package api

import "net/http"

// ClientIP returns the client address of r: the host part of RemoteAddr,
// which ovp-hub's root middleware has already rewritten according to
// OVP_TRUSTED_PROXIES. It is the address the login lockout keys on, for
// other hub packages that need to key on the client (the public status
// page rate limiter).
func ClientIP(r *http.Request) string { return clientIP(r) }
