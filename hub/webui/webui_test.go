package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

const testIndex = `<!doctype html><title>panel</title><div id="app"></div>`

func builtPanel() fstest.MapFS {
	return fstest.MapFS{
		"index.html":           {Data: []byte(testIndex)},
		"assets/app-3f9a1c.js": {Data: []byte(`console.log("app")`)},
		"assets/_plugin.css":   {Data: []byte(`body{}`)},
		"favicon.svg":          {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)},
		"sw.js":                {Data: []byte(`self.addEventListener("fetch",()=>{})`)},
		"manifest.webmanifest": {Data: []byte(`{"name":"OmniViewPlus"}`)},
	}
}

func get(h http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestServesFilesAndFallsBackToIndex(t *testing.T) {
	h := newHandler(builtPanel())
	cases := []struct {
		target    string
		status    int
		bodyHas   string
		typeHas   string
		cacheCtrl string
	}{
		{"/", 200, testIndex, "text/html", "no-cache"},
		{"/index.html", 200, testIndex, "text/html", "no-cache"},
		// Client-side routes (spec 14.2) reload as the panel.
		{"/devices/12", 200, testIndex, "text/html", "no-cache"},
		{"/settings/users", 200, testIndex, "text/html", "no-cache"},
		{"/login?next=%2Fboard", 200, testIndex, "text/html", "no-cache"},
		// Real files.
		{"/assets/app-3f9a1c.js", 200, `console.log("app")`, "text/javascript", "public, max-age=31536000, immutable"},
		{"/assets/_plugin.css", 200, "body{}", "text/css", "public, max-age=31536000, immutable"},
		{"/favicon.svg", 200, "<svg", "image/svg+xml", "no-cache"},
		{"/sw.js", 200, "addEventListener", "text/javascript", "no-cache"},
		{"/manifest.webmanifest", 200, "OmniViewPlus", "application/manifest+json", "no-cache"},
		// Missing files with an extension are 404s, not HTML.
		{"/assets/app-old.js", 404, "", "", ""},
		{"/robots.txt", 404, "", "", ""},
		{"/install.sh", 404, "", "", ""},
		// A directory is not a file: it is treated as a route.
		{"/assets", 200, testIndex, "text/html", "no-cache"},
		// Prefixes owned by other handlers never get the panel.
		{"/api/v1/unknown", 404, "", "", ""},
		{"/api", 404, "", "", ""},
		{"/ws/agent", 404, "", "", ""},
		{"/dl/ovp-agent_0.1.0_linux_amd64", 404, "", "", ""},
		{"/API/x", 404, "", "", ""},
		{"//api/x", 404, "", "", ""},
		{"/api/", 404, "", "", ""},
		{"/Ws/x", 404, "", "", ""},
		{"/dl", 404, "", "", ""},
		// Traversal is cleaned and stays inside the root.
		{"/assets/../index.html", 200, testIndex, "text/html", "no-cache"},
	}
	for _, c := range cases {
		rec := get(h, "GET", c.target)
		if rec.Code != c.status {
			t.Errorf("GET %s: status = %d; want %d", c.target, rec.Code, c.status)
			continue
		}
		if c.status != 200 {
			if strings.Contains(rec.Body.String(), "<div id=\"app\">") {
				t.Errorf("GET %s: a 404 carried the panel's HTML", c.target)
			}
			continue
		}
		if !strings.Contains(rec.Body.String(), c.bodyHas) {
			t.Errorf("GET %s: body = %q; want it to contain %q", c.target, rec.Body.String(), c.bodyHas)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, c.typeHas) {
			t.Errorf("GET %s: Content-Type = %q; want it to contain %q", c.target, ct, c.typeHas)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != c.cacheCtrl {
			t.Errorf("GET %s: Cache-Control = %q; want %q", c.target, cc, c.cacheCtrl)
		}
	}
}

func TestMethods(t *testing.T) {
	h := newHandler(builtPanel())
	rec := get(h, "HEAD", "/devices/12")
	if rec.Code != 200 || rec.Body.Len() != 0 || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("HEAD: %d, %d body bytes, %q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Type"))
	}
	for _, m := range []string{"POST", "PUT", "DELETE", "PATCH"} {
		rec := get(h, m, "/")
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s /: %d, Allow %q", m, rec.Code, rec.Header().Get("Allow"))
		}
	}
}

// The checked-in placeholder directory, served the way a nowebui build serves it.
func TestPlaceholderDirectoryServesEveryRoute(t *testing.T) {
	h := newHandler(os.DirFS("placeholder"))
	for _, target := range []string{"/", "/devices/12", "/login"} {
		rec := get(h, "GET", target)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "does not include the web panel") {
			t.Errorf("GET %s: %d %q", target, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
			t.Errorf("GET %s: Content-Type = %q", target, rec.Header().Get("Content-Type"))
		}
	}
	if rec := get(h, "GET", "/api/v1/x"); rec.Code != 404 {
		t.Errorf("/api/v1/x = %d; want 404", rec.Code)
	}
}

// A filesystem without index.html must not answer page requests with 200.
func TestMissingIndexIsNotFound(t *testing.T) {
	h := newHandler(fstest.MapFS{"assets/x.js": {Data: []byte("x")}})
	if rec := get(h, "GET", "/devices/12"); rec.Code != 404 {
		t.Errorf("page without index.html = %d; want 404", rec.Code)
	}
	if rec := get(h, "GET", "/assets/x.js"); rec.Code != 200 {
		t.Errorf("existing asset = %d; want 200", rec.Code)
	}
}

// The placeholder must obey the hub's Content-Security-Policy
// (default-src 'self'; style-src 'self' 'unsafe-inline'): no scripts, no remote resources.
func TestPlaceholderObeysCSP(t *testing.T) {
	raw, err := os.ReadFile("placeholder/index.html")
	if err != nil {
		t.Fatal(err)
	}
	page := strings.ToLower(string(raw))
	if regexp.MustCompile(`(?i)\son[a-z]+\s*=`).MatchString(page) {
		t.Error("placeholder/index.html contains an inline event handler")
	}
	for _, banned := range []string{"<script", "javascript:", "<link", "<img", "<iframe", "@import", "url(", "http://", "https://", `="//`} {
		if strings.Contains(page, banned) {
			t.Errorf("placeholder/index.html contains %q", banned)
		}
	}
	if !strings.Contains(page, "omniviewplus") || !strings.Contains(page, "网页面板") {
		t.Error("placeholder/index.html must name the product and carry the Chinese text")
	}
}

// Whatever this build embeds, the exported handler answers a page request with HTML.
func TestHandlerOfThisBuild(t *testing.T) {
	rec := get(Handler(), "GET", "/devices/12")
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") || rec.Body.Len() == 0 {
		t.Fatalf("Handler(): %d %q, %d body bytes", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}
}
