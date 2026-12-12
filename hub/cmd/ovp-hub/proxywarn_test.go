package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/config"
)

func TestProxyStartupWarning(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	cases := []struct {
		name string
		cfg  config.Config
		warn bool
	}{
		{"https, no certificate, no proxy", config.Config{PublicURL: "https://mon.example.com"}, true},
		{"https with a certificate", config.Config{PublicURL: "https://mon.example.com", TLSCert: "/etc/ovp/cert.pem"}, false},
		{"https with a trusted proxy", config.Config{PublicURL: "https://mon.example.com", TrustedProxies: proxies}, false},
		{"http", config.Config{PublicURL: "http://mon.example.com"}, false},
		{"no public_url", config.Config{}, false},
	}
	for _, c := range cases {
		got := proxyStartupWarning(&c.cfg)
		if (got != "") != c.warn {
			t.Errorf("%s: warning %q, want one: %v", c.name, got, c.warn)
		}
		if c.warn && !strings.Contains(got, "OVP_TRUSTED_PROXIES") {
			t.Errorf("%s: warning %q does not name OVP_TRUSTED_PROXIES", c.name, got)
		}
	}
}

// lockedBuffer collects log output written from handler goroutines.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Split(strings.TrimSpace(l.b.String()), "\n")
}

func TestWarnForwarded(t *testing.T) {
	var buf lockedBuffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	served := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { served++ })
	h := warnForwarded(next, nil, log)

	do := func(peer string, hdr map[string]string) {
		t.Helper()
		req := httptest.NewRequest("GET", "http://hub.test/", nil)
		req.RemoteAddr = peer
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	do("192.0.2.1:4000", nil)
	if buf.b.Len() != 0 {
		t.Fatalf("a request without forwarding headers logged: %q", buf.lines())
	}
	do("192.0.2.7:4000", map[string]string{"X-Forwarded-Proto": "https"})
	do("192.0.2.8:4000", map[string]string{"X-Forwarded-For": "203.0.113.9"})
	do("192.0.2.9:4000", map[string]string{"X-Forwarded-For": "203.0.113.9", "X-Forwarded-Proto": "https"})
	if served != 4 {
		t.Fatalf("served %d requests, want 4", served)
	}
	lines := buf.lines()
	if len(lines) != 1 || !strings.Contains(lines[0], "level=WARN") ||
		!strings.Contains(lines[0], "peer=192.0.2.7:4000") || !strings.Contains(lines[0], "OVP_TRUSTED_PROXIES") {
		t.Fatalf("log lines %q; want one WARN naming the first peer and OVP_TRUSTED_PROXIES", lines)
	}

	// With a trusted proxy there is nothing to warn about: next is returned.
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	if got := warnForwarded(next, trusted, log); reflect.ValueOf(got).Pointer() != reflect.ValueOf(next).Pointer() {
		t.Fatal("warnForwarded with trusted proxies did not return next")
	}
}
