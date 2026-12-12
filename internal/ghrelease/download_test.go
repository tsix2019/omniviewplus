package ghrelease_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

const assetName = "ovp-agent_0.2.0_linux_amd64.tar.gz"

func published(t *testing.T) (*ghtest.Server, *ghrelease.Client, *ghrelease.Release) {
	t.Helper()
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", map[string][]byte{assetName: []byte("genuine payload")})
	c := newClient(gh, "")
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return gh, c, rel
}

func assertNoFiles(t *testing.T, dst string) {
	t.Helper()
	for _, p := range []string{dst, dst + ".part"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s must not exist after a failed download", p)
		}
	}
}

func requested(gh *ghtest.Server, suffix string) bool {
	for _, r := range gh.Requests() {
		if strings.HasSuffix(r.Path, suffix) {
			return true
		}
	}
	return false
}

func TestDownloadVerifiedAsset(t *testing.T) {
	_, c, rel := published(t)
	dst := filepath.Join(t.TempDir(), assetName)
	if err := c.Download(context.Background(), rel, assetName, dst); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "genuine payload" {
		t.Fatalf("content = %q, err = %v", got, err)
	}
	if _, err := os.Stat(dst + ".part"); !os.IsNotExist(err) {
		t.Error(".part file left behind")
	}
}

func TestDownloadRejectsTamperedAsset(t *testing.T) {
	gh, c, rel := published(t)
	gh.Replace(assetName, []byte("malicious payload"))
	dst := filepath.Join(t.TempDir(), assetName)
	err := c.Download(context.Background(), rel, assetName, dst)
	if !errors.Is(err, ghrelease.ErrChecksum) {
		t.Fatalf("got %v, want ErrChecksum", err)
	}
	assertNoFiles(t, dst)
}

func TestDownloadRejectsBadSignatureBeforeFetchingAsset(t *testing.T) {
	gh, c, rel := published(t)
	gh.Replace("SHA256SUMS.sig", []byte("AAAA\n"))
	dst := filepath.Join(t.TempDir(), assetName)
	err := c.Download(context.Background(), rel, assetName, dst)
	if !errors.Is(err, ghrelease.ErrBadSignature) {
		t.Fatalf("got %v, want ErrBadSignature", err)
	}
	assertNoFiles(t, dst)
	if requested(gh, "/"+assetName) {
		t.Error("asset was downloaded although the signature is invalid")
	}
}

func TestDownloadRejectsTamperedSums(t *testing.T) {
	gh, c, rel := published(t)
	// An attacker who swaps the payload and rewrites SHA256SUMS still cannot sign it.
	gh.Replace(assetName, []byte("malicious payload"))
	gh.Replace("SHA256SUMS", []byte("7d0bc4b6b8a1a4bc7d3a3f1f2f4f26a1d2b1d5a8a4f7c1a2b3c4d5e6f7a8b9c0  "+assetName+"\n"))
	dst := filepath.Join(t.TempDir(), assetName)
	if err := c.Download(context.Background(), rel, assetName, dst); !errors.Is(err, ghrelease.ErrBadSignature) {
		t.Fatalf("got %v, want ErrBadSignature", err)
	}
	assertNoFiles(t, dst)
}

func TestDownloadRejectsUnlistedAsset(t *testing.T) {
	gh, c, _ := published(t)
	gh.Replace("extra.bin", []byte("not in SHA256SUMS"))
	rel, err := c.Latest(context.Background()) // refresh so extra.bin is among the assets
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "extra.bin")
	if err := c.Download(context.Background(), rel, "extra.bin", dst); !errors.Is(err, ghrelease.ErrNotListed) {
		t.Fatalf("got %v, want ErrNotListed", err)
	}
	assertNoFiles(t, dst)
}

func TestDownloadUnknownAsset(t *testing.T) {
	_, c, rel := published(t)
	if err := c.Download(context.Background(), rel, "nope.tar.gz", filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("expected an error for an asset the release does not have")
	}
}

func TestDownloadThroughMirrorStillVerifies(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", map[string][]byte{assetName: []byte("genuine payload")})
	c := newClient(gh, "https://mirror.example/") // trailing slash must be tolerated
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), assetName)
	if err := c.Download(context.Background(), rel, assetName, dst); err != nil {
		t.Fatal(err)
	}
	for _, r := range gh.Requests()[1:] { // everything after the API call
		if r.Host != "mirror.example" {
			t.Errorf("download request went to %q, want mirror.example", r.Host)
		}
		if ua := r.Header.Get("User-Agent"); ua != "OmniViewPlus" {
			t.Errorf("User-Agent = %q", ua)
		}
	}

	gh.Replace(assetName, []byte("malicious payload"))
	if err := c.Download(context.Background(), rel, assetName, dst+"2"); !errors.Is(err, ghrelease.ErrChecksum) {
		t.Fatalf("mirror must not weaken verification: got %v", err)
	}
}

// redirectingClient wraps the fake's client the way GitHub behaves: every
// github.com download answers 302 to objects.githubusercontent.com, a different
// host, which then serves the file. seen records the headers of each request
// the client sent to the redirect target.
func redirectingClient(gh *ghtest.Server, seen *[]http.Header) *http.Client {
	base := gh.Client().Transport
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "github.com":
			return &http.Response{StatusCode: http.StatusFound, Status: "302 Found", Request: r, Body: http.NoBody,
				Header: http.Header{"Location": {"https://objects.githubusercontent.com" + r.URL.Path + "?token=signed"}}}, nil
		case "objects.githubusercontent.com":
			*seen = append(*seen, r.Header.Clone())
			r2 := r.Clone(r.Context())
			r2.URL.Host = "github.com"
			r2.URL.RawQuery = ""
			return base.RoundTrip(r2)
		}
		return base.RoundTrip(r)
	})}
}

func TestDownloadFollowsCrossHostRedirect(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", map[string][]byte{assetName: []byte("genuine payload")})
	var seen []http.Header
	c := &ghrelease.Client{Repo: repo, HTTP: redirectingClient(gh, &seen)}
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), assetName)
	if err := c.Download(context.Background(), rel, assetName, dst); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); string(got) != "genuine payload" {
		t.Fatalf("content = %q", got)
	}
	if len(seen) != 3 { // SHA256SUMS, SHA256SUMS.sig and the asset
		t.Fatalf("redirect target got %d requests, want 3", len(seen))
	}
	for _, h := range seen {
		for k := range h {
			if k != "User-Agent" { // in particular no Referer leaking the original URL
				t.Errorf("redirected request carries header %q", k)
			}
		}
		if ua := h.Get("User-Agent"); ua != "OmniViewPlus" {
			t.Errorf("User-Agent = %q", ua)
		}
	}
}

func TestDownloadRedirectCap(t *testing.T) {
	_, c, rel := published(t)
	n := 0
	c.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		n++
		if n > 50 { // without a cap the loop would never end; fail fast instead
			return nil, errors.New("transport: too many requests")
		}
		return &http.Response{StatusCode: http.StatusFound, Status: "302 Found", Request: r, Body: http.NoBody,
			Header: http.Header{"Location": {fmt.Sprintf("https://hop%d.example/x", n)}}}, nil
	})}
	dst := filepath.Join(t.TempDir(), assetName)
	if err := c.Download(context.Background(), rel, assetName, dst); err == nil {
		t.Fatal("expected an error after too many redirects")
	}
	if n > 11 {
		t.Errorf("made %d requests, cap not applied", n)
	}
	assertNoFiles(t, dst)
}

func TestDownloadIgnoresCallerCookieJar(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", map[string][]byte{assetName: []byte("genuine payload")})
	var seen []http.Header
	hc := redirectingClient(gh, &seen)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"https://github.com/", "https://objects.githubusercontent.com/"} {
		u, _ := url.Parse(raw)
		jar.SetCookies(u, []*http.Cookie{{Name: "session", Value: "secret", Path: "/"}})
	}
	hc.Jar = jar
	n := 0
	// A caller's CheckRedirect still applies on top of the cap.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { n++; return nil }
	c := &ghrelease.Client{Repo: repo, HTTP: hc}
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Download(context.Background(), rel, assetName, filepath.Join(t.TempDir(), assetName)); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3 {
		t.Fatalf("redirect target got %d requests, want 3", len(seen))
	}
	for _, h := range seen {
		if v := h.Get("Cookie"); v != "" {
			t.Errorf("Cookie header sent: %q", v)
		}
	}
	if n != 3 {
		t.Errorf("caller's CheckRedirect ran %d times, want 3", n)
	}
}

func TestDownloadReplacesExistingDestination(t *testing.T) {
	_, c, rel := published(t)
	dst := filepath.Join(t.TempDir(), assetName)
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst+".part", []byte("stale partial download"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.Download(context.Background(), rel, assetName, dst); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); string(got) != "genuine payload" {
		t.Fatalf("content = %q", got)
	}
	if _, err := os.Stat(dst + ".part"); !os.IsNotExist(err) {
		t.Error(".part file left behind")
	}
}

func TestDownloadFailureKeepsExistingDestination(t *testing.T) {
	gh, c, rel := published(t)
	gh.Replace(assetName, []byte("malicious payload"))
	dst := filepath.Join(t.TempDir(), assetName)
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.Download(context.Background(), rel, assetName, dst); !errors.Is(err, ghrelease.ErrChecksum) {
		t.Fatalf("got %v, want ErrChecksum", err)
	}
	if got, _ := os.ReadFile(dst); string(got) != "old" {
		t.Errorf("existing dst changed to %q", got)
	}
	if _, err := os.Stat(dst + ".part"); !os.IsNotExist(err) {
		t.Error(".part file left behind")
	}
}

// assetTransport serves everything from the fake except the asset itself,
// whose response comes from serve.
func assetTransport(gh *ghtest.Server, serve func(*http.Request) (*http.Response, error)) *http.Client {
	base := gh.Client().Transport
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/"+assetName) {
			return serve(r)
		}
		return base.RoundTrip(r)
	})}
}

// cancelReader returns a few bytes, cancels the download's context, and then
// fails the way a transport does once its context is gone.
type cancelReader struct {
	ctx    context.Context
	cancel context.CancelFunc
	sent   bool
}

func (r *cancelReader) Read(p []byte) (int, error) {
	if !r.sent {
		r.sent = true
		r.cancel()
		return copy(p, "genu"), nil
	}
	return 0, r.ctx.Err()
}

func TestDownloadCancelledMidStreamRemovesPart(t *testing.T) {
	gh, c, rel := published(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.HTTP = assetTransport(gh, func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{}, Request: r, ContentLength: -1,
			Body: io.NopCloser(&cancelReader{ctx: ctx, cancel: cancel})}, nil
	})
	dst := filepath.Join(t.TempDir(), assetName)
	if err := c.Download(ctx, rel, assetName, dst); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
	assertNoFiles(t, dst)
}

func TestDownloadRejectsOversizedAsset(t *testing.T) {
	gh, c, rel := published(t)
	ghrelease.SetMaxAssetBodyForTesting(t, 8)
	for _, length := range []int64{-1, 15} { // streamed without a length, and declared up front
		c.HTTP = assetTransport(gh, func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{}, Request: r, ContentLength: length,
				Body: io.NopCloser(strings.NewReader("genuine payload"))}, nil
		})
		dst := filepath.Join(t.TempDir(), assetName)
		err := c.Download(context.Background(), rel, assetName, dst)
		if err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Errorf("length %d: got %v, want a size error", length, err)
		}
		assertNoFiles(t, dst)
	}
}

func TestDownloadBoundsSumsAndSignature(t *testing.T) {
	cases := map[string][]byte{
		"SHA256SUMS":     []byte(strings.Repeat("x", 1<<20+1)),
		"SHA256SUMS.sig": []byte(strings.Repeat("A", 1<<10+1)),
	}
	for name, data := range cases {
		gh, c, rel := published(t)
		gh.Replace(name, data)
		dst := filepath.Join(t.TempDir(), assetName)
		err := c.Download(context.Background(), rel, assetName, dst)
		if err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Errorf("%s: got %v, want a size error", name, err)
		}
		if requested(gh, "/"+assetName) {
			t.Errorf("%s: asset was downloaded", name)
		}
		assertNoFiles(t, dst)
	}
}

func TestDownloadRejectsInvalidAssetName(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", map[string][]byte{assetName: []byte("genuine payload")})
	c := newClient(gh, "")
	rel := &ghrelease.Release{Version: "0.2.0", Assets: map[string]string{
		"../evil": "https://github.com/" + repo + "/releases/download/v0.2.0/" + assetName,
	}}
	if err := c.Download(context.Background(), rel, "../evil", filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("expected an error for an invalid asset name")
	}
	if n := len(gh.Requests()); n != 0 {
		t.Errorf("made %d requests for an invalid name", n)
	}
}

// Mirrors are user config and may carry credentials; errors must not echo them.
func TestDownloadErrorsDoNotLeakMirrorSecrets(t *testing.T) {
	_, c, rel := published(t)
	c.Mirror = "https://usr-secret:pw-secret@mirror.example/tok-secret?key=q-secret"
	c.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("dial failed for %s (user %s)", r.URL.String(), r.URL.User.Username())
	})}
	err := c.Download(context.Background(), rel, assetName, filepath.Join(t.TempDir(), assetName))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, s := range []string{"usr-secret", "pw-secret", "tok-secret", "q-secret"} {
		if strings.Contains(err.Error(), s) {
			t.Errorf("error leaks %q: %v", s, err)
		}
	}
}

func TestSumsReturnsVerifiedFiles(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("1.2.3", map[string][]byte{assetName: []byte("genuine payload")})
	c := newClient(gh, "")
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sums, sig, err := c.Sums(context.Background(), rel)
	if err != nil {
		t.Fatal(err)
	}
	if string(sums) != string(gh.File("1.2.3", "SHA256SUMS")) || string(sig) != string(gh.File("1.2.3", "SHA256SUMS.sig")) {
		t.Fatalf("Sums returned other bytes than were published:\n%s\n%s", sums, sig)
	}
	if ghrelease.ParseSums(sums)[assetName] == "" {
		t.Errorf("%s not listed in %q", assetName, sums)
	}
}

func TestSumsRejectsBadSignature(t *testing.T) {
	gh, c, rel := published(t)
	gh.Replace("SHA256SUMS.sig", []byte(strings.Repeat("A", 86)+"==\n"))
	sums, sig, err := c.Sums(context.Background(), rel)
	if !errors.Is(err, ghrelease.ErrBadSignature) {
		t.Fatalf("got %v, want ErrBadSignature", err)
	}
	if sums != nil || sig != nil {
		t.Error("Sums returned bytes together with an error")
	}
}

func TestSumsBoundsSizes(t *testing.T) {
	for name, data := range map[string][]byte{
		"SHA256SUMS":     []byte(strings.Repeat("x", 1<<20+1)),
		"SHA256SUMS.sig": []byte(strings.Repeat("A", 1<<10+1)),
	} {
		gh, c, rel := published(t)
		gh.Replace(name, data)
		if _, _, err := c.Sums(context.Background(), rel); err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Errorf("%s: got %v, want a size error", name, err)
		}
	}
}

// TestSumsWithoutKey uses a plain file server instead of ghtest.New, which
// would install a test key: the build's placeholder key stays in place.
func TestSumsWithoutKey(t *testing.T) {
	if ghrelease.HasKey() {
		t.Skip("a real release key is embedded")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch path.Base(r.URL.Path) {
		case "SHA256SUMS":
			fmt.Fprintf(w, "%064x  %s\n", 1, assetName)
		case "SHA256SUMS.sig":
			fmt.Fprintln(w, strings.Repeat("A", 86)+"==")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	rel := &ghrelease.Release{Version: "1.2.3", Assets: map[string]string{
		"SHA256SUMS":     srv.URL + "/SHA256SUMS",
		"SHA256SUMS.sig": srv.URL + "/SHA256SUMS.sig",
	}}
	c := &ghrelease.Client{Repo: repo, HTTP: srv.Client()}
	if _, _, err := c.Sums(context.Background(), rel); !errors.Is(err, ghrelease.ErrNoKey) {
		t.Fatalf("got %v, want ErrNoKey", err)
	}
}
