// Package ghtest is a fake GitHub for tests: a releases API, release assets
// and a download mirror, all served by one httptest server.
package ghtest

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghreleasetest"
)

// Request records one request as the fake saw it. Host is the host the client
// originally asked for (api.github.com, github.com or a mirror host).
type Request struct {
	Host   string
	Path   string
	Header http.Header
}

type Server struct {
	tb   testing.TB
	srv  *httptest.Server
	priv ed25519.PrivateKey
	repo string

	mu        sync.Mutex
	latest    string                       // the version Publish was last called with
	releases  map[string]map[string][]byte // version -> file name -> content
	apiStatus int
	reqs      []Request
}

// New starts a fake GitHub for repo ("owner/name") and makes ghrelease trust
// its signing key for the duration of the test.
func New(tb testing.TB, repo string) *Server {
	tb.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		tb.Fatal(err)
	}
	ghreleasetest.SetPublicKey(tb, pub)
	s := &Server{tb: tb, priv: priv, repo: repo, releases: map[string]map[string][]byte{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	tb.Cleanup(s.srv.Close)
	return s
}

// Publish makes version the latest release with the given assets plus a
// correctly signed SHA256SUMS and SHA256SUMS.sig. Releases published earlier
// stay available under /releases/tags/v<version> and their download paths;
// publishing the same version again replaces its files.
func (s *Server) Publish(version string, assets map[string][]byte) {
	s.PublishListed(version, assets, nil)
}

// PublishListed is Publish with extra files that SHA256SUMS lists but that
// are not uploaded, as GoReleaser's checksum.extra_files does for the
// uncompressed agents a hub bundles.
func (s *Server) PublishListed(version string, assets, listed map[string][]byte) {
	all := make(map[string][]byte, len(assets)+len(listed))
	for n, d := range listed {
		all[n] = d
	}
	for n, d := range assets {
		all[n] = d
	}
	var sums bytes.Buffer
	for _, n := range sortedKeys(all) {
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(all[n]), n)
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(s.priv, sums.Bytes())) + "\n"

	s.mu.Lock()
	defer s.mu.Unlock()
	s.latest = version
	files := map[string][]byte{"SHA256SUMS": sums.Bytes(), "SHA256SUMS.sig": []byte(sig)}
	for n, d := range assets {
		files[n] = d
	}
	s.releases[version] = files
}

// Replace overwrites (or adds) a file of the latest release without
// re-signing, to simulate tampering or a file missing from SHA256SUMS.
func (s *Server) Replace(name string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.releases[s.latest] == nil {
		s.releases[s.latest] = map[string][]byte{}
	}
	s.releases[s.latest][name] = data
}

// File returns the content of a published release file, or nil.
func (s *Server) File(version, name string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.releases[version][name]...)
}

func (s *Server) SetAPIStatus(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.apiStatus = code
}

func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.reqs...)
}

// Client returns an HTTP client whose every request lands on the fake,
// whatever host it was addressed to.
func (s *Server) Client() *http.Client {
	target, err := url.Parse(s.srv.URL)
	if err != nil {
		s.tb.Fatal(err)
	}
	return &http.Client{Transport: rewrite{target: target}}
}

type rewrite struct{ target *url.URL }

func (rt rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	r2 := req.Clone(req.Context())
	r2.URL = &url.URL{Scheme: rt.target.Scheme, Host: rt.target.Host, Path: "/" + req.URL.Host + req.URL.Path}
	r2.Host = ""
	return http.DefaultTransport.RoundTrip(r2)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	host, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	rest = "/" + rest

	s.mu.Lock()
	s.reqs = append(s.reqs, Request{Host: host, Path: rest, Header: r.Header.Clone()})
	latest, status := s.latest, s.apiStatus
	s.mu.Unlock()

	api := "/repos/" + s.repo + "/releases/"
	download := "/" + s.repo + "/releases/download/v"
	switch {
	case host == "api.github.com" && (rest == api+"latest" || strings.HasPrefix(rest, api+"tags/v")):
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		version := latest
		if rest != api+"latest" {
			version = strings.TrimPrefix(rest, api+"tags/v")
		}
		if !s.has(version) {
			http.NotFound(w, r)
			return
		}
		s.writeRelease(w, version)
	case host == "github.com" && strings.HasPrefix(rest, download):
		s.writeAsset(w, r, strings.TrimPrefix(rest, download))
	case strings.HasPrefix(rest, "/https://github.com"+download): // any mirror host
		s.writeAsset(w, r, strings.TrimPrefix(rest, "/https://github.com"+download))
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) has(version string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.releases[version]
	return version != "" && ok
}

func (s *Server) writeRelease(w http.ResponseWriter, version string) {
	type asset struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	}
	body := struct {
		TagName    string  `json:"tag_name"`
		HTMLURL    string  `json:"html_url"`
		Draft      bool    `json:"draft"`
		Prerelease bool    `json:"prerelease"`
		Assets     []asset `json:"assets"`
	}{
		TagName: "v" + version,
		HTMLURL: "https://github.com/" + s.repo + "/releases/tag/v" + version,
	}
	s.mu.Lock()
	for n := range s.releases[version] {
		body.Assets = append(body.Assets, asset{
			Name: n,
			URL:  "https://github.com/" + s.repo + "/releases/download/v" + version + "/" + n,
		})
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}

// writeAsset serves "<version>/<name>".
func (s *Server) writeAsset(w http.ResponseWriter, r *http.Request, versionAndName string) {
	version, name, _ := strings.Cut(versionAndName, "/")
	s.mu.Lock()
	data, ok := s.releases[version][name]
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(data)
}

// TarGz builds a .tar.gz archive. Files are stored with mode 0755.
func TarGz(files map[string][]byte) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range sortedKeys(files) {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(files[name])), Typeflag: tar.TypeReg})
		tw.Write(files[name])
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// Zip builds a .zip archive.
func Zip(files map[string][]byte) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range sortedKeys(files) {
		f, _ := zw.Create(name)
		f.Write(files[name])
	}
	zw.Close()
	return buf.Bytes()
}

func sortedKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
