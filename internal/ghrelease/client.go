package ghrelease

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/semver"
)

const (
	apiBase    = "https://api.github.com"
	userAgent  = "OmniViewPlus"
	maxAPIBody = 4 << 20
)

var ErrNoRelease = errors.New("ghrelease: no published release")

type Release struct {
	Version  string // without the "v" prefix
	NotesURL string
	Assets   map[string]string // file name -> download URL
}

type Client struct {
	Repo   string // meta.Repo
	Mirror string // OVP_GITHUB_MIRROR, may be empty
	HTTP   *http.Client
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// get sends a GET that carries nothing but a fixed User-Agent. Redirects to
// another host are refused: the API answer must come from the API host.
// Same-host redirects are capped at 10, unless the caller's client has its own
// CheckRedirect, which then replaces that cap (the host check still applies).
// The caller's cookie jar is never used.
func (c *Client) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	hc := *c.client() // shallow copy so the caller's client is untouched
	hc.Jar = nil
	prev := hc.CheckRedirect
	hc.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if r.URL.Host != via[0].URL.Host {
			return fmt.Errorf("ghrelease: refusing redirect to another host %q", r.URL.Host)
		}
		if prev != nil {
			return prev(r, via)
		}
		if len(via) >= 10 {
			return errors.New("ghrelease: stopped after 10 redirects")
		}
		return nil
	}
	return hc.Do(req)
}

// Latest returns the newest non-draft, non-prerelease release. The API is
// always contacted directly; the mirror only applies to downloads.
func (c *Client) Latest(ctx context.Context) (*Release, error) {
	resp, err := c.get(ctx, apiBase+"/repos/"+c.Repo+"/releases/latest")
	if err != nil {
		return nil, fmt.Errorf("ghrelease: query latest release: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNoRelease
	case (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests) &&
		(resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != ""):
		return nil, fmt.Errorf("ghrelease: GitHub API rate limit (status %d)", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("ghrelease: GitHub API returned %s", resp.Status)
	}
	var body struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIBody)).Decode(&body); err != nil {
		return nil, fmt.Errorf("ghrelease: decode latest release: %w", err)
	}
	version := strings.TrimPrefix(body.TagName, "v")
	if strings.HasPrefix(version, "v") || strings.HasPrefix(version, "V") || !semver.Valid(version) {
		return nil, fmt.Errorf("ghrelease: latest release has an invalid tag %q", body.TagName)
	}
	rel := &Release{Version: version, NotesURL: body.HTMLURL, Assets: make(map[string]string, len(body.Assets))}
	for _, a := range body.Assets {
		if !validName(a.Name) {
			continue // never expose names that fail the SHA256SUMS name rule
		}
		rel.Assets[a.Name] = a.URL
	}
	return rel, nil
}
