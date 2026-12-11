package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strings"
	"testing"
)

// statusGet sends a GET to url with the given Host (when not empty) and
// X-Forwarded-For (when not empty) and returns the status code and the
// Retry-After header.
func statusGet(t *testing.T, c *http.Client, url, host, xff string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, resp.Header.Get("Retry-After")
}

// The v0.4 display features are wired into serve: the needs-attention
// list, dashboards, status page management and the public status routes
// are mounted, statuspage.Public.Wrap isolates a custom domain (also right
// after a restart, from the primed domain table), and realIP stays outside
// Wrap, so the public rate limit keys on X-Forwarded-For only when the
// peer is a trusted proxy (OVP_TRUSTED_PROXIES).
func TestServeStatusPagesAndForwardedFor(t *testing.T) {
	const domain = "status.example.test"
	const limit = 60 // statuspage.publicRateLimit
	dir := filepath.Join(t.TempDir(), "data")

	// 1. The loopback peer is not a trusted proxy.
	s := startServeArgs(t, dir, "--trusted-proxies", "192.0.2.0/24")
	base := "http://" + s.addr
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	resp, err := c.Post(base+"/api/v1/setup", "application/json", strings.NewReader(setupJSON(t, dir)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/v1/setup = %d", resp.StatusCode)
	}
	for path, want := range map[string]string{
		"/api/v1/attention":  `"generated_at"`,
		"/api/v1/dashboards": `"next_cursor":null`,
	} {
		if code, _, body := httpGet(t, c, base+path); code != 200 || !strings.Contains(body, want) {
			t.Fatalf("GET %s = %d %q", path, code, body)
		}
	}
	page := `{"slug":"main","title":"Main","domain":"` + domain + `","published":true,` +
		`"items":[{"type":"heading","id":0,"name":"Core"}]}`
	req, _ := http.NewRequest(http.MethodPost, base+"/api/v1/status-pages", strings.NewReader(page))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	resp, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/v1/status-pages = %d", resp.StatusCode)
	}

	public := base + "/api/v1/public/status/main"
	anon := &http.Client{}
	// A spoofed X-Forwarded-For from an untrusted peer changes nothing:
	// every request counts against the peer's own budget.
	for i := range limit {
		if code, _ := statusGet(t, anon, public, "", fmt.Sprintf("203.0.113.%d", i+1)); code != 200 {
			t.Fatalf("untrusted peer, request %d = %d; want 200", i+1, code)
		}
	}
	if code, retry := statusGet(t, anon, public, "", "198.51.100.1"); code != 429 || retry == "" {
		t.Fatalf("untrusted peer over the limit with a new spoofed XFF = %d (Retry-After %q); want 429", code, retry)
	}
	// The custom domain gets the page shell and nothing of the panel.
	if code, _ := statusGet(t, anon, base+"/", domain, ""); code != 200 {
		t.Fatalf("GET / on the custom domain = %d; want the page shell", code)
	}
	if code, _ := statusGet(t, c, base+"/api/v1/me", domain, ""); code != 404 {
		t.Fatalf("GET /api/v1/me on the custom domain = %d; want 404", code)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}

	// 2. Restarted with the loopback peer as a trusted proxy: the
	// forwarded client is the key, and the limiter starts empty.
	s = startServeArgs(t, dir, "--trusted-proxies", "127.0.0.1/32")
	base = "http://" + s.addr
	public = base + "/api/v1/public/status/main"
	// The domain table loaded at start keeps the custom domain isolated.
	if code, _ := statusGet(t, anon, base+"/login", domain, ""); code != 404 {
		t.Fatalf("GET /login on the custom domain after a restart = %d; want 404", code)
	}
	for i := range limit {
		if code, _ := statusGet(t, anon, public, "", "203.0.113.10"); code != 200 {
			t.Fatalf("trusted proxy, request %d for one client = %d; want 200", i+1, code)
		}
	}
	if code, retry := statusGet(t, anon, public, "", "203.0.113.10"); code != 429 || retry == "" {
		t.Fatalf("trusted proxy, client over the limit = %d (Retry-After %q); want 429", code, retry)
	}
	if code, _ := statusGet(t, anon, public, "", "203.0.113.11"); code != 200 {
		t.Fatalf("trusted proxy, another client = %d; want 200", code)
	}
	if code, _ := statusGet(t, anon, public, "", ""); code != 200 {
		t.Fatalf("trusted proxy itself, no XFF = %d; want 200", code)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}
