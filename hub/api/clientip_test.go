package api

import (
	"net/http/httptest"
	"testing"
)

// TestClientIPExported: other hub packages (the public status page rate
// limiter) key on the same address as the login lockout.
func TestClientIPExported(t *testing.T) {
	for remote, want := range map[string]string{
		"192.0.2.1:40000":      "192.0.2.1",
		"[2001:db8::1]:443":    "2001:db8::1",
		"not-a-host-port-pair": "not-a-host-port-pair",
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		r.Header.Set("X-Forwarded-For", "198.51.100.1")
		if got := ClientIP(r); got != want || got != clientIP(r) {
			t.Errorf("ClientIP(%q) = %q, want %q", remote, got, want)
		}
	}
}
