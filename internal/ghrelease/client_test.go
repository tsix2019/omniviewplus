package ghrelease_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sort"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

const repo = "tsix2019/omniviewplus"

func newClient(gh *ghtest.Server, mirror string) *ghrelease.Client {
	return &ghrelease.Client{Repo: repo, Mirror: mirror, HTTP: gh.Client()}
}

func TestLatestReturnsReleaseWithoutVPrefix(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", map[string][]byte{"ovp-agent_0.2.0_linux_amd64.tar.gz": []byte("x")})

	rel, err := newClient(gh, "").Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "0.2.0" {
		t.Errorf("Version = %q, want 0.2.0", rel.Version)
	}
	if rel.NotesURL != "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0" {
		t.Errorf("NotesURL = %q", rel.NotesURL)
	}
	want := "https://github.com/tsix2019/omniviewplus/releases/download/v0.2.0/ovp-agent_0.2.0_linux_amd64.tar.gz"
	if rel.Assets["ovp-agent_0.2.0_linux_amd64.tar.gz"] != want {
		t.Errorf("asset URL = %q", rel.Assets["ovp-agent_0.2.0_linux_amd64.tar.gz"])
	}
	if _, ok := rel.Assets["SHA256SUMS.sig"]; !ok {
		t.Error("SHA256SUMS.sig missing from Assets")
	}
}

// Privacy: an update check carries no identifying information.
func TestLatestSendsOnlyUserAgent(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", nil)
	if _, err := newClient(gh, "").Latest(context.Background()); err != nil {
		t.Fatal(err)
	}
	reqs := gh.Requests()
	if len(reqs) != 1 {
		t.Fatalf("got %d requests, want 1", len(reqs))
	}
	if ua := reqs[0].Header.Get("User-Agent"); ua != "OmniViewPlus" {
		t.Errorf("User-Agent = %q, want OmniViewPlus", ua)
	}
	var names []string
	for k := range reqs[0].Header {
		names = append(names, http.CanonicalHeaderKey(k))
	}
	sort.Strings(names)
	for _, n := range names {
		if n != "User-Agent" && n != "Accept-Encoding" {
			t.Errorf("unexpected request header %q", n)
		}
	}
}

func TestLatestNeverUsesMirrorForAPI(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("0.2.0", nil)
	if _, err := newClient(gh, "https://mirror.example").Latest(context.Background()); err != nil {
		t.Fatal(err)
	}
	if host := gh.Requests()[0].Host; host != "api.github.com" {
		t.Errorf("API request went to %q, want api.github.com", host)
	}
}

func TestLatestErrors(t *testing.T) {
	gh := ghtest.New(t, repo)
	c := newClient(gh, "")

	if _, err := c.Latest(context.Background()); !errors.Is(err, ghrelease.ErrNoRelease) {
		t.Errorf("no release: got %v, want ErrNoRelease", err)
	}

	gh.Publish("0.2.0", nil)
	gh.SetAPIStatus(http.StatusForbidden) // e.g. rate limited
	if _, err := c.Latest(context.Background()); err == nil || errors.Is(err, ghrelease.ErrNoRelease) {
		t.Errorf("403: got %v, want a generic error", err)
	}

	gh.SetAPIStatus(0)
	gh.Publish("not-a-version", nil)
	if _, err := c.Latest(context.Background()); err == nil {
		t.Error("invalid tag: expected an error")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResp(r *http.Request, body string) *http.Response {
	return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{}, Request: r,
		Body: io.NopCloser(strings.NewReader(body))}
}

func TestLatestSkipsUnsafeAssetNames(t *testing.T) {
	body := `{"tag_name":"v1.2.3","html_url":"u","assets":[
		{"name":"good_1.tar.gz","browser_download_url":"https://x/good"},
		{"name":"../evil","browser_download_url":"https://x/evil"},
		{"name":"a/b","browser_download_url":"https://x/slash"},
		{"name":"","browser_download_url":"https://x/empty"}]}`
	c := &ghrelease.Client{Repo: repo, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResp(r, body), nil
	})}}
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rel.Assets) != 1 || rel.Assets["good_1.tar.gz"] == "" {
		t.Errorf("Assets = %v, want only good_1.tar.gz", rel.Assets)
	}
}

func TestLatestRefusesCrossHostRedirect(t *testing.T) {
	var hosts []string
	c := &ghrelease.Client{Repo: repo, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		hosts = append(hosts, r.URL.Host)
		if r.URL.Host == "api.github.com" {
			return &http.Response{StatusCode: 302, Status: "302 Found", Request: r, Body: http.NoBody,
				Header: http.Header{"Location": {"https://evil.example/x"}}}, nil
		}
		return jsonResp(r, `{"tag_name":"v9.9.9"}`), nil
	})}}
	if _, err := c.Latest(context.Background()); err == nil {
		t.Fatal("expected an error for a cross-host redirect")
	}
	for _, h := range hosts {
		if h == "evil.example" {
			t.Error("the redirect target was contacted")
		}
	}
}

func TestLatestBoundsResponseBody(t *testing.T) {
	huge := `{"tag_name":"v1.0.0","html_url":"` + strings.Repeat("a", 5<<20) + `"}`
	c := &ghrelease.Client{Repo: repo, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResp(r, huge), nil
	})}}
	if _, err := c.Latest(context.Background()); err == nil {
		t.Error("expected an error for an oversized response")
	}
}

func TestLatestRejectsDoubleVTag(t *testing.T) {
	for _, tag := range []string{"vv1.2.3", "vV1.2.3"} {
		c := &ghrelease.Client{Repo: repo, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return jsonResp(r, `{"tag_name":"`+tag+`"}`), nil
		})}}
		if _, err := c.Latest(context.Background()); err == nil {
			t.Errorf("tag %q: expected an error", tag)
		}
	}
}

func TestLatestIgnoresCallerCookieJar(t *testing.T) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("https://api.github.com/")
	jar.SetCookies(u, []*http.Cookie{{Name: "session", Value: "secret", Path: "/"}})
	var got http.Header
	c := &ghrelease.Client{Repo: repo, HTTP: &http.Client{Jar: jar, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		got = r.Header.Clone()
		return jsonResp(r, `{"tag_name":"v1.0.0"}`), nil
	})}}
	if _, err := c.Latest(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := got.Get("Cookie"); v != "" {
		t.Errorf("Cookie header sent: %q", v)
	}
}

func TestLatestStatusErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		hdr    http.Header
		rate   bool
	}{
		{"403 remaining 0", 403, http.Header{"X-Ratelimit-Remaining": {"0"}}, true},
		{"429 retry-after", 429, http.Header{"Retry-After": {"60"}}, true},
		{"429 plain", 429, http.Header{}, false},
		{"403 plain", 403, http.Header{}, false},
	}
	for _, tc := range cases {
		c := &ghrelease.Client{Repo: repo, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Status: "x", Request: r, Header: tc.hdr,
				Body: io.NopCloser(strings.NewReader("SECRET-BODY"))}, nil
		})}}
		_, err := c.Latest(context.Background())
		if err == nil || errors.Is(err, ghrelease.ErrNoRelease) {
			t.Fatalf("%s: got %v", tc.name, err)
		}
		if got := strings.Contains(err.Error(), "rate limit"); got != tc.rate {
			t.Errorf("%s: rate-limit message = %v, err %q", tc.name, got, err)
		}
		if strings.Contains(err.Error(), "SECRET-BODY") {
			t.Errorf("%s: error echoes the body", tc.name)
		}
	}
}

func TestLatestNonJSONBody(t *testing.T) {
	c := &ghrelease.Client{Repo: repo, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResp(r, "<html>captive portal</html>"), nil
	})}}
	if _, err := c.Latest(context.Background()); err == nil {
		t.Error("expected an error for a non-JSON body")
	}
}

func TestLatestSameHostRedirectCap(t *testing.T) {
	n := 0
	c := &ghrelease.Client{Repo: repo, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		n++
		return &http.Response{StatusCode: 302, Status: "302 Found", Request: r, Body: http.NoBody,
			Header: http.Header{"Location": {"https://api.github.com/loop"}}}, nil
	})}}
	if _, err := c.Latest(context.Background()); err == nil {
		t.Fatal("expected an error after too many redirects")
	}
	if n > 11 {
		t.Errorf("made %d requests, cap not applied", n)
	}
}

func TestReleaseByVersion(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("1.0.0", map[string][]byte{"ovp-agent_1.0.0_linux_amd64": []byte("one")})
	gh.Publish("1.1.0", map[string][]byte{"ovp-agent_1.1.0_linux_amd64": []byte("two")})
	c := newClient(gh, "")

	rel, err := c.ReleaseByVersion(context.Background(), "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "1.0.0" || rel.Assets["ovp-agent_1.0.0_linux_amd64"] == "" || rel.Assets["ovp-agent_1.1.0_linux_amd64"] != "" {
		t.Fatalf("ReleaseByVersion(1.0.0) = %+v", rel)
	}
	if !strings.HasSuffix(gh.Requests()[0].Path, "/releases/tags/v1.0.0") || gh.Requests()[0].Host != "api.github.com" {
		t.Errorf("request = %+v", gh.Requests()[0])
	}
	// The old release's files are still served.
	sums, _, err := c.Sums(context.Background(), rel)
	if err != nil {
		t.Fatal(err)
	}
	if ghrelease.ParseSums(sums)["ovp-agent_1.0.0_linux_amd64"] == "" {
		t.Errorf("1.0.0 SHA256SUMS = %q", sums)
	}

	latest, err := c.Latest(context.Background())
	if err != nil || latest.Version != "1.1.0" {
		t.Fatalf("Latest = %+v, %v; want 1.1.0", latest, err)
	}
}

func TestReleaseByVersionNeverUsesMirror(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("1.0.0", nil)
	if _, err := newClient(gh, "https://mirror.example/").ReleaseByVersion(context.Background(), "1.0.0"); err != nil {
		t.Fatal(err)
	}
	if r := gh.Requests(); len(r) != 1 || r[0].Host != "api.github.com" {
		t.Errorf("requests = %+v", r)
	}
}

func TestReleaseByVersionMismatchedTag(t *testing.T) {
	body := `{"tag_name":"v1.0.1","html_url":"u","assets":[]}`
	c := &ghrelease.Client{Repo: repo, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResp(r, body), nil
	})}}
	if rel, err := c.ReleaseByVersion(context.Background(), "1.0.0"); err == nil {
		t.Fatalf("got %+v, want an error", rel)
	}
}

func TestReleaseByVersionNotFound(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("1.1.0", nil)
	if _, err := newClient(gh, "").ReleaseByVersion(context.Background(), "1.0.0"); !errors.Is(err, ghrelease.ErrNoRelease) {
		t.Fatalf("got %v, want ErrNoRelease", err)
	}
}

func TestReleaseByVersionRejectsInvalidVersions(t *testing.T) {
	gh := ghtest.New(t, repo)
	gh.Publish("1.0.0", nil)
	c := newClient(gh, "")
	for _, v := range []string{"", "v1.0.0", "1.0", "1.0.0/../../x", "latest"} {
		if _, err := c.ReleaseByVersion(context.Background(), v); err == nil {
			t.Errorf("ReleaseByVersion(%q): expected an error", v)
		}
	}
	if n := len(gh.Requests()); n != 0 {
		t.Errorf("made %d requests for invalid versions", n)
	}
}
