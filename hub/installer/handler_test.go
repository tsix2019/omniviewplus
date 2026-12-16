package installer

import (
	"bytes"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/update"
)

func newRepoMux(t *testing.T, publicURL, version string) (*http.ServeMux, *update.Repo) {
	t.Helper()
	src := t.TempDir()
	for name, content := range map[string]string{
		"ovp-agent_0.1.0_linux_amd64":       "old-agent",
		"ovp-agent_0.2.0_linux_amd64":       "agent-linux",
		"ovp-agent_0.2.0_windows_amd64.exe": "agent-windows",
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := update.OpenRepo(filepath.Join(t.TempDir(), "agents"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Import(src); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	New(Options{Repo: repo, PublicURL: publicURL, Version: version}).Register(mux)
	return mux, repo
}

func newMux(t *testing.T, publicURL, version string) *http.ServeMux {
	t.Helper()
	mux, _ := newRepoMux(t, publicURL, version)
	return mux
}

func do(mux *http.ServeMux, method, path, host string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if host != "" {
		req.Host = host
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func get(mux *http.ServeMux, path, host string) *httptest.ResponseRecorder {
	return do(mux, http.MethodGet, path, host, nil)
}

func TestInstallScriptsUsePublicURL(t *testing.T) {
	mux := newMux(t, "https://mon.example.com/", "0.2.0")

	sh := get(mux, "/install.sh", "")
	if sh.Code != http.StatusOK {
		t.Fatalf("install.sh status = %d", sh.Code)
	}
	if !strings.Contains(sh.Body.String(), "HUB_DEFAULT='https://mon.example.com'") || strings.Contains(sh.Body.String(), "@@HUB_URL@@") {
		t.Error("install.sh was not rendered with the public URL")
	}

	ps := get(mux, "/install.ps1", "")
	if ps.Code != http.StatusOK || !strings.Contains(ps.Body.String(), "$HubDefault = 'https://mon.example.com'") {
		t.Errorf("install.ps1 was not rendered with the public URL (status %d)", ps.Code)
	}

	for path, rec := range map[string]*httptest.ResponseRecorder{"/install.sh": sh, "/install.ps1": ps} {
		for k, want := range map[string]string{
			"Content-Type":           "text/plain; charset=utf-8",
			"Cache-Control":          "no-store",
			"X-Content-Type-Options": "nosniff",
		} {
			if got := rec.Header().Get(k); got != want {
				t.Errorf("%s %s = %q, want %q", path, k, got, want)
			}
		}
	}
}

func TestInstallScriptFallsBackToRequestHost(t *testing.T) {
	mux := newMux(t, "", "0.2.0")
	body := get(mux, "/install.sh", "hub.lan:4399").Body.String()
	if !strings.Contains(body, "HUB_DEFAULT='http://hub.lan:4399'") {
		t.Error("install.sh should use the request host when public_url is empty")
	}
	body = get(mux, "/install.ps1", "[fd00::1]:4399").Body.String()
	if !strings.Contains(body, "$HubDefault = 'http://[fd00::1]:4399'") {
		t.Error("install.ps1 should use the request host when public_url is empty")
	}
}

// Spec 19.3: https when the request arrived over TLS, or when its direct peer
// is a trusted proxy that forwarded https. The root middleware records that
// with api.NoteForwardedProto before it rewrites RemoteAddr; the cases below
// do the same. X-Forwarded-Host is never used.
func TestHubURLScheme(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	const proxyPeer, otherPeer = "10.1.2.3:5555", "203.0.113.9:5555"
	for _, tc := range []struct {
		name      string
		publicURL string
		trusted   []netip.Prefix // nil: trusted_proxies is not configured
		peer      string         // direct peer (RemoteAddr before rewriting)
		tls       bool
		header    map[string]string
		want      string
	}{
		{name: "plain", peer: otherPeer, want: "http://hub.lan:4399"},
		{name: "direct TLS", peer: otherPeer, tls: true, want: "https://hub.lan:4399"},
		{name: "trusted proxy says https", trusted: trusted, peer: proxyPeer,
			header: map[string]string{"X-Forwarded-Proto": "https"}, want: "https://hub.lan:4399"},
		{name: "trusted proxy says http", trusted: trusted, peer: proxyPeer,
			header: map[string]string{"X-Forwarded-Proto": "http"}, want: "http://hub.lan:4399"},
		{name: "trusted proxy without header", trusted: trusted, peer: proxyPeer, want: "http://hub.lan:4399"},
		{name: "header without trusted_proxies", peer: proxyPeer,
			header: map[string]string{"X-Forwarded-Proto": "https"}, want: "http://hub.lan:4399"},
		{name: "trusted_proxies configured, untrusted direct peer forges the header", trusted: trusted, peer: otherPeer,
			header: map[string]string{"X-Forwarded-Proto": "https"}, want: "http://hub.lan:4399"},
		{name: "forwarded host ignored", trusted: trusted, peer: proxyPeer,
			header: map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-Host": "evil.example"}, want: "https://hub.lan:4399"},
		{name: "public_url wins", publicURL: "https://mon.example.com/", trusted: trusted, peer: proxyPeer,
			header: map[string]string{"X-Forwarded-Proto": "http"}, want: "https://mon.example.com"},
		{name: "public_url wins over TLS host", publicURL: "http://mon.example.com:8080/ovp", peer: otherPeer, tls: true,
			want: "http://mon.example.com:8080/ovp"},
		{name: "unsafe public_url", publicURL: "https://mon.example.com/'x", peer: otherPeer, want: ""},
	} {
		h := New(Options{PublicURL: tc.publicURL, Version: "0.2.0"})
		req := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
		req.Host = "hub.lan:4399"
		req.RemoteAddr = tc.peer
		if tc.tls {
			req.TLS = &tls.ConnectionState{}
		}
		for k, v := range tc.header {
			req.Header.Set(k, v)
		}
		req = api.NoteForwardedProto(req, tc.trusted)
		if got := h.hubURL(req); got != tc.want {
			t.Errorf("%s: hubURL = %q, want %q", tc.name, got, tc.want)
		}
	}

	// The handler must not read the header itself: without the middleware's
	// note, a forwarded-proto header changes nothing.
	req := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
	req.Host = "hub.lan:4399"
	req.RemoteAddr = proxyPeer
	req.Header.Set("X-Forwarded-Proto", "https")
	if got := New(Options{Version: "0.2.0"}).hubURL(req); got != "http://hub.lan:4399" {
		t.Errorf("handler read X-Forwarded-Proto itself: hubURL = %q", got)
	}
}

// The scripts and the panel's install commands derive the address the same way.
func TestHubURLMatchesAPIBaseURL(t *testing.T) {
	for _, pub := range []string{"", "https://mon.example.com/", "https://x/a b"} {
		for _, host := range []string{"hub.lan:4399", "evil;id", `a"b`} {
			req := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
			req.Host = host
			if got, want := New(Options{PublicURL: pub, Version: "0.2.0"}).hubURL(req), api.BaseURL(req, pub); got != want {
				t.Errorf("public_url %q, host %q: hubURL = %q, api.BaseURL = %q", pub, host, got, want)
			}
		}
	}
}

// renderedDefault returns the quoted value on the first line of script that
// starts (after indentation) with prefix, the line where the placeholder was.
// Later lines also assign the empty string (when the placeholder was not
// replaced), so a substring search for the empty assignment proves nothing.
func renderedDefault(script, prefix string) (string, bool) {
	for _, line := range strings.Split(script, "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, prefix); ok {
			v, ok := strings.CutSuffix(rest, "'")
			return v, ok
		}
	}
	return "", false
}

func TestInstallScriptIgnoresHostileHostHeader(t *testing.T) {
	mux := newMux(t, "", "0.2.0")
	for _, host := range []string{
		"evil'; rm -rf / #", "a b", "x$(id)", "h`id`", `h"x`, `h\x`, "h;id", "h&id", "h|id",
		"h\tx", "h\x00x", "hé.example", "h?x", "h#x", "h@evil",
	} {
		rec := get(mux, "/install.sh", host)
		if got, ok := renderedDefault(rec.Body.String(), "HUB_DEFAULT='"); rec.Code != http.StatusOK || !ok || got != "" {
			t.Errorf("host %q leaked into install.sh: %q (status %d)", host, got, rec.Code)
		}
		rec = get(mux, "/install.ps1", host)
		if got, ok := renderedDefault(rec.Body.String(), "$HubDefault = '"); rec.Code != http.StatusOK || !ok || got != "" {
			t.Errorf("host %q leaked into install.ps1: %q (status %d)", host, got, rec.Code)
		}
	}
}

func TestDownloadServesWhitelistedAgentFiles(t *testing.T) {
	mux, repo := newRepoMux(t, "", "0.2.0")

	ok := get(mux, "/dl/ovp-agent_0.2.0_linux_amd64", "")
	if ok.Code != http.StatusOK || ok.Body.String() != "agent-linux" {
		t.Fatalf("status = %d, body = %q", ok.Code, ok.Body.String())
	}
	for k, want := range map[string]string{
		"Content-Type":           "application/octet-stream",
		"Content-Disposition":    `attachment; filename=ovp-agent_0.2.0_linux_amd64`,
		"X-Content-Type-Options": "nosniff",
		"Accept-Ranges":          "bytes",
		"Content-Length":         "11",
	} {
		if got := ok.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	win := get(mux, "/dl/ovp-agent_0.2.0_windows_amd64.exe", "")
	if win.Code != http.StatusOK || win.Body.String() != "agent-windows" {
		t.Errorf("windows agent: status = %d, body = %q", win.Code, win.Body.String())
	}

	sums := get(mux, "/dl/SHA256SUMS", "")
	if sums.Code != http.StatusOK {
		t.Fatalf("SHA256SUMS status = %d", sums.Code)
	}
	listing := sums.Body.String()
	if !strings.Contains(listing, "  ovp-agent_0.2.0_linux_amd64\n") || !strings.Contains(listing, "  ovp-agent_0.2.0_windows_amd64.exe\n") {
		t.Errorf("SHA256SUMS incomplete:\n%s", listing)
	}
	if strings.Contains(listing, "0.1.0") {
		t.Errorf("SHA256SUMS lists an agent older than the hub:\n%s", listing)
	}
	if want := repo.Sums("0.2.0"); !bytes.Equal(sums.Body.Bytes(), want) {
		t.Errorf("SHA256SUMS = %q, want Repo.Sums = %q", listing, want)
	}
	for k, want := range map[string]string{
		"Content-Type":           "text/plain; charset=utf-8",
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
	} {
		if got := sums.Header().Get(k); got != want {
			t.Errorf("SHA256SUMS %s = %q, want %q", k, got, want)
		}
	}
	if cd := sums.Header().Get("Content-Disposition"); cd != "" {
		t.Errorf("SHA256SUMS Content-Disposition = %q", cd)
	}
}

// The release bundles ovp-agent_<v>_freebsd_amd64 in the hub archive (Task
// 15); /dl/ serves and lists it like the other agents, and install.sh
// downloads exactly that name on FreeBSD.
func TestDownloadServesFreeBSDAgent(t *testing.T) {
	mux, repo := newRepoMux(t, "", "0.2.0")
	src := t.TempDir()
	name := "ovp-agent_0.2.0_freebsd_amd64"
	if err := os.WriteFile(filepath.Join(src, name), []byte("agent-freebsd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Import(src); err != nil {
		t.Fatal(err)
	}
	rec := get(mux, "/dl/"+name, "")
	if rec.Code != http.StatusOK || rec.Body.String() != "agent-freebsd" {
		t.Fatalf("status = %d, body = %q", rec.Code, rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != "attachment; filename="+name {
		t.Errorf("Content-Disposition = %q", cd)
	}
	if sums := get(mux, "/dl/SHA256SUMS", "").Body.String(); !strings.Contains(sums, "  "+name+"\n") {
		t.Errorf("SHA256SUMS does not list %s:\n%s", name, sums)
	}
}

func TestDownloadRange(t *testing.T) {
	mux := newMux(t, "", "0.2.0")
	rec := do(mux, http.MethodGet, "/dl/ovp-agent_0.2.0_linux_amd64", "", map[string]string{"Range": "bytes=6-"})
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "linux" {
		t.Errorf("range: status = %d, body = %q", rec.Code, rec.Body.String())
	}
}

func TestDownloadHead(t *testing.T) {
	mux := newMux(t, "", "0.2.0")
	for path, length := range map[string]string{
		"/dl/ovp-agent_0.2.0_linux_amd64": "11",
		"/dl/SHA256SUMS":                  "", // checked against GET below
		"/install.sh":                     "",
	} {
		rec := do(mux, http.MethodHead, path, "", nil)
		if rec.Code != http.StatusOK {
			t.Errorf("HEAD %s = %d", path, rec.Code)
			continue
		}
		if length != "" && rec.Header().Get("Content-Length") != length {
			t.Errorf("HEAD %s Content-Length = %q, want %s", path, rec.Header().Get("Content-Length"), length)
		}
	}
	head := do(mux, http.MethodHead, "/dl/SHA256SUMS", "", nil)
	if want := get(mux, "/dl/SHA256SUMS", "").Body.Len(); head.Header().Get("Content-Length") != strconv.Itoa(want) {
		t.Errorf("HEAD SHA256SUMS Content-Length = %q, want %d", head.Header().Get("Content-Length"), want)
	}
	if head.Body.Len() != 0 {
		t.Errorf("HEAD SHA256SUMS wrote a body")
	}
}

func TestDownloadRejectsEverythingElse(t *testing.T) {
	mux := newMux(t, "", "0.2.0")
	for _, path := range []string{
		"/dl/ovp-agent_0.1.0_linux_amd64",     // exists, but older than the hub
		"/dl/ovp-agent_0.2.0_linux_arm64",     // valid name, not in the repository
		"/dl/ovp-agent_0.2.0_netbsd_amd64",    // unknown platform
		"/dl/ovp-agent_0.2.0_freebsd_amd64",   // valid name, not in the repository
		"/dl/ovp-agent_0.2.0_freebsd_arm64",   // freebsd is built for amd64 only
		"/dl/ovp-agent_0.2.0_linux_s390x",     // unknown architecture
		"/dl/ovp-agent_0.2.0_windows_amd64",   // windows without .exe
		"/dl/ovp-agent_0.2.0_linux_amd64.exe", // .exe on linux
		"/dl/ovp-agent_v0.2.0_linux_amd64",    // "v" prefix
		"/dl/ovp-agent_0.3.0_linux_amd64",     // newer, not in the repository
		"/dl/OVP-AGENT_0.2.0_LINUX_AMD64",     // case matters
		"/dl/ovp-agent_0.2.0_linux_amd64%00",  // NUL
		"/dl/ovp-agent_0.2.0_linux_amd64%20",  // trailing space
		"/dl/..%2Fmaster.key",                 // encoded slash
		"/dl/..%2fmaster.key",                 // encoded slash, lower case
		"/dl/..%2F0.2.0%2Fovp-agent_0.2.0_linux_amd64",
		"/dl/0.2.0%2Fovp-agent_0.2.0_linux_amd64", // encoded slash into the version directory
		"/dl/..%5Cmaster.key",                     // encoded backslash
		"/dl/master.key",
		"/dl/config.yaml",
		"/dl/SHA256SUMS.sig",
		"/dl/sha256sums",
		"/dl/",
	} {
		if rec := get(mux, path, ""); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, rec.Code)
		}
	}
	for _, path := range []string{"/dl/%2e%2e/master.key", "/dl/0.2.0/ovp-agent_0.2.0_linux_amd64", "/dl/../update.db"} {
		if rec := get(mux, path, ""); rec.Code == http.StatusOK {
			t.Errorf("GET %s = 200, traversal must never succeed", path)
		}
	}
	// A 404 carries no detail about why.
	if body := get(mux, "/dl/ovp-agent_0.1.0_linux_amd64", "").Body.String(); body != "404 page not found\n" {
		t.Errorf("404 body = %q", body)
	}
}

// A stored file that is no longer a regular file is not served.
func TestDownloadRefusesNonRegularFile(t *testing.T) {
	mux, repo := newRepoMux(t, "", "0.2.0")
	f, ok := repo.Get("ovp-agent_0.2.0_linux_amd64")
	if !ok {
		t.Fatal("agent missing from the repository")
	}
	p := repo.Path(f)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if rec := get(mux, "/dl/ovp-agent_0.2.0_linux_amd64", ""); rec.Code != http.StatusNotFound {
		t.Errorf("directory in place of the agent: status = %d, want 404", rec.Code)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if rec := get(mux, "/dl/ovp-agent_0.2.0_linux_amd64", ""); rec.Code != http.StatusNotFound {
		t.Errorf("missing agent file: status = %d, want 404", rec.Code)
	}
}

func TestDevelopmentBuildServesAllVersions(t *testing.T) {
	mux := newMux(t, "", "dev")
	if rec := get(mux, "/dl/ovp-agent_0.1.0_linux_amd64", ""); rec.Code != http.StatusOK {
		t.Errorf("dev hub should serve every bundled agent, got %d", rec.Code)
	}
}

func TestInstallerRoutesAreGetOnly(t *testing.T) {
	mux := newMux(t, "", "0.2.0")
	for _, path := range []string{"/install.sh", "/install.ps1", "/dl/ovp-agent_0.2.0_linux_amd64", "/dl/SHA256SUMS"} {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
			if rec := do(mux, method, path, "", nil); rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s %s = %d, want 405", method, path, rec.Code)
			}
		}
	}
}

// On the hub's root mux the routes sit next to the catch-all "/" that serves
// the API and the web panel; the more specific patterns must win for GET and
// HEAD. Other methods and deeper /dl/ paths fall through to the catch-all,
// whose web panel answers 405 for non-GET methods and 404 under dl/.
func TestRoutesWinOverCatchAll(t *testing.T) {
	_, repo := newRepoMux(t, "", "0.2.0")
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	New(Options{Repo: repo, Version: "0.2.0"}).Register(mux)
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/install.sh", http.StatusOK},
		{http.MethodHead, "/install.ps1", http.StatusOK},
		{http.MethodGet, "/dl/SHA256SUMS", http.StatusOK},
		{http.MethodGet, "/dl/ovp-agent_0.2.0_linux_amd64", http.StatusOK},
		{http.MethodGet, "/dl/master.key", http.StatusNotFound},
		{http.MethodGet, "/dl/0.2.0/ovp-agent_0.2.0_linux_amd64", http.StatusTeapot},
		{http.MethodPost, "/install.sh", http.StatusTeapot},
	} {
		if rec := do(mux, c.method, c.path, "hub.lan", nil); rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, rec.Code, c.want)
		}
	}
}
