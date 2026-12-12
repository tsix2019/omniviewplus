package ghrelease

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/semver"
)

const (
	apiBase    = "https://api.github.com"
	userAgent  = "OmniViewPlus"
	maxAPIBody = 4 << 20

	maxSumsBody = 1 << 20 // SHA256SUMS
	maxSigBody  = 1 << 10 // SHA256SUMS.sig

	maxRedirects = 10

	minScrubLen = 4 // shorter URL pieces are not scrubbed from error text
)

// maxAssetBody bounds a downloaded release asset. A variable only so tests can
// lower it.
var maxAssetBody int64 = 512 << 20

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
	return c.release(ctx, "/releases/latest", "latest release")
}

// ReleaseByVersion returns the release tagged v<version>. version is a semver
// without the "v" prefix, and the returned release must carry exactly that
// version. Like Latest it always asks the API directly, never the mirror. A
// missing release is ErrNoRelease.
func (c *Client) ReleaseByVersion(ctx context.Context, version string) (*Release, error) {
	if !semver.Valid(version) || strings.HasPrefix(version, "v") || strings.HasPrefix(version, "V") {
		return nil, fmt.Errorf("ghrelease: invalid release version %q", version)
	}
	rel, err := c.release(ctx, "/releases/tags/v"+url.PathEscape(version), "release v"+version)
	if err != nil {
		return nil, err
	}
	if rel.Version != version {
		return nil, fmt.Errorf("ghrelease: release v%s answered with version %q", version, rel.Version)
	}
	return rel, nil
}

// release queries the releases API at /repos/<repo><path>; what names the
// release in errors.
func (c *Client) release(ctx context.Context, path, what string) (*Release, error) {
	resp, err := c.get(ctx, apiBase+"/repos/"+c.Repo+path)
	if err != nil {
		return nil, fmt.Errorf("ghrelease: query %s: %w", what, err)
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
		return nil, fmt.Errorf("ghrelease: decode %s: %w", what, err)
	}
	version := strings.TrimPrefix(body.TagName, "v")
	if strings.HasPrefix(version, "v") || strings.HasPrefix(version, "V") || !semver.Valid(version) {
		return nil, fmt.Errorf("ghrelease: %s has an invalid tag %q", what, body.TagName)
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

// downloadURL applies the mirror prefix: "<mirror>/<original URL>".
func (c *Client) downloadURL(orig string) string {
	if c.Mirror == "" {
		return orig
	}
	return strings.TrimRight(c.Mirror, "/") + "/" + orig
}

// fetch sends a download GET (SHA256SUMS, SHA256SUMS.sig or an asset). Like
// get it carries nothing but the User-Agent and never uses the caller's cookie
// jar, but unlike get it follows redirects to other hosts: GitHub serves
// release files from objects.githubusercontent.com, and mirrors may redirect
// too. That is safe because a download is trusted only once its signature and
// checksum verify, never because of the host it came from.
//
// Redirects are capped at 10; a caller's CheckRedirect, if any, runs as well.
// The Referer header net/http adds on a redirect is removed, so the original
// (possibly credential-carrying mirror) URL is not sent to the next host.
func (c *Client) fetch(ctx context.Context, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	hc := *c.client() // shallow copy so the caller's client is untouched
	hc.Jar = nil
	prev := hc.CheckRedirect
	hc.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		r.Header.Del("Referer")
		if len(via) >= maxRedirects {
			return fmt.Errorf("ghrelease: stopped after %d redirects", maxRedirects)
		}
		if prev != nil {
			return prev(r, via)
		}
		return nil
	}
	return hc.Do(req)
}

// downloadError is the error for a failed request or body read of name. It
// never contains the request URL, because the mirror prefix is user config
// and may embed credentials: the *url.Error wrapper (which quotes the URL) is
// dropped, any remaining parts of rawURL and the mirror are replaced with
// "***", and only context.Canceled and context.DeadlineExceeded stay
// reachable through errors.Is.
func (c *Client) downloadError(name, rawURL string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	msg := err.Error()
	if strings.HasPrefix(msg, "failed to parse Location header") {
		msg = "invalid redirect response" // net/http quotes the Location value
	}
	e := &scrubbedError{msg: "ghrelease: download " + name + ": " + c.scrub(msg, rawURL)}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		e.wrap = context.DeadlineExceeded
	case errors.Is(err, context.Canceled):
		e.wrap = context.Canceled
	}
	return e
}

// scrub replaces rawURL, the mirror and their credential-bearing parts
// (userinfo, path, query) in text with "***". Without a mirror the download
// URLs are public GitHub URLs and nothing is replaced. Pieces shorter than
// minScrubLen are left alone so that messages such as "dial tcp 1.2.3.4" are
// not garbled; dropping the *url.Error wrapper already removes the full URL.
func (c *Client) scrub(text, rawURL string) string {
	if c.Mirror == "" {
		return text
	}
	olds := []string{rawURL, c.Mirror, strings.TrimRight(c.Mirror, "/")}
	for _, raw := range []string{rawURL, c.Mirror} {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		olds = append(olds, u.String(), u.Redacted(), u.RawQuery, u.Path, u.EscapedPath())
		for _, vs := range u.Query() {
			olds = append(olds, vs...)
		}
		if u.User != nil {
			pw, _ := u.User.Password()
			olds = append(olds, u.User.String(), u.User.Username(), pw)
		}
	}
	// Longest first so a full URL is replaced before the pieces inside it.
	sort.SliceStable(olds, func(i, j int) bool { return len(olds[i]) > len(olds[j]) })
	pairs := make([]string, 0, 2*len(olds))
	for _, o := range olds {
		if len(strings.Trim(o, "/")) >= minScrubLen {
			pairs = append(pairs, o, "***")
		}
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// scrubbedError carries an already scrubbed message. It wraps nothing except a
// context sentinel, so no unscrubbed error is reachable through errors.As.
type scrubbedError struct {
	msg  string
	wrap error
}

func (e *scrubbedError) Error() string { return e.msg }
func (e *scrubbedError) Unwrap() error { return e.wrap }

func errTooLarge(name string, limit int64) error {
	return fmt.Errorf("ghrelease: download %s: exceeds %d bytes", name, limit)
}

// fetchSmall downloads the release file name, which must be at most limit
// bytes.
func (c *Client) fetchSmall(ctx context.Context, rel *Release, name string, limit int64) ([]byte, error) {
	orig, ok := rel.Assets[name]
	if !ok {
		return nil, fmt.Errorf("ghrelease: release %s has no %s", rel.Version, name)
	}
	u := c.downloadURL(orig)
	resp, err := c.fetch(ctx, u)
	if err != nil {
		return nil, c.downloadError(name, u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ghrelease: download %s: HTTP status %d", name, resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return nil, errTooLarge(name, limit)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, c.downloadError(name, u, err)
	}
	if int64(len(b)) > limit {
		return nil, errTooLarge(name, limit)
	}
	return b, nil
}

// Sums downloads SHA256SUMS (at most 1 MiB) and SHA256SUMS.sig (at most
// 1 KiB) of rel and verifies the signature with the embedded public key. It
// returns both files exactly as downloaded, or an error (ErrNoKey,
// ErrBadSignature, a download or size error) and no bytes.
//
// The same replay rule as for VerifySums applies: the files prove only that
// the release key signed them, not which release they came from.
func (c *Client) Sums(ctx context.Context, rel *Release) (sums, sig []byte, err error) {
	sums, err = c.fetchSmall(ctx, rel, "SHA256SUMS", maxSumsBody)
	if err != nil {
		return nil, nil, err
	}
	sig, err = c.fetchSmall(ctx, rel, "SHA256SUMS.sig", maxSigBody)
	if err != nil {
		return nil, nil, err
	}
	if err := VerifySums(sums, sig); err != nil {
		return nil, nil, err
	}
	return sums, sig, nil
}

// Download fetches the release file asset into dst.
//
// It first downloads SHA256SUMS (at most 1 MiB) and SHA256SUMS.sig (at most
// 1 KiB) and verifies the signature with the embedded public key; if that
// fails, the asset is never requested. asset must pass the SHA256SUMS name rule
// and be listed in the verified SHA256SUMS, or Download returns ErrNotListed.
// The asset (at most 512 MiB) is streamed to dst+".part" and its SHA-256 is
// compared with the listed one (ErrChecksum on mismatch); only then is the
// file renamed to dst, atomically replacing any existing file. On every error,
// a cancelled ctx included, dst+".part" is removed and dst is left untouched.
//
// asset must be a versioned name such as ovp-agent_<version>_<os>_<arch>.tar.gz
// whose version is rel.Version, which comes from the GitHub API and never from
// the mirror. A signed SHA256SUMS does not bind a version, so only a versioned
// name stops a mirror from replaying an older signed release (see VerifySums
// and the replay note in the plan's watch list).
//
// With Mirror set, the three downloads go to "<mirror>/<original URL>"; the
// verification is unchanged. Redirects, also to other hosts, are followed (up
// to 10), and errors never contain the mirror URL.
//
// Concurrent calls with the same dst are not supported: they share dst+".part"
// and may remove or rename each other's partial file. Callers should download
// into a private temporary directory (os.MkdirTemp) and move the result from
// there.
func (c *Client) Download(ctx context.Context, rel *Release, asset, dst string) error {
	if !validName(asset) {
		return fmt.Errorf("ghrelease: invalid asset name %q", asset)
	}
	orig, ok := rel.Assets[asset]
	if !ok {
		return fmt.Errorf("ghrelease: release %s has no asset %q", rel.Version, asset)
	}
	sums, _, err := c.Sums(ctx, rel)
	if err != nil {
		return err
	}
	want, ok := ParseSums(sums)[asset]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotListed, asset)
	}

	u := c.downloadURL(orig)
	resp, err := c.fetch(ctx, u)
	if err != nil {
		return c.downloadError(asset, u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ghrelease: download %s: HTTP status %d", asset, resp.StatusCode)
	}
	limit := maxAssetBody
	if resp.ContentLength > limit {
		return errTooLarge(asset, limit)
	}

	tmp := dst + ".part"
	// Drop a stale partial file and create a fresh one exclusively, so the
	// download never writes through a file or link that was already there.
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("ghrelease: remove stale %s: %w", tmp, err)
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("ghrelease: create %s: %w", tmp, err)
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, limit+1))
	closeErr := f.Close() // before rename or remove: Windows cannot do either on an open file
	switch {
	case copyErr != nil:
		os.Remove(tmp)
		return c.downloadError(asset, u, copyErr)
	case closeErr != nil:
		os.Remove(tmp)
		return fmt.Errorf("ghrelease: write %s: %w", tmp, closeErr)
	case n > limit:
		os.Remove(tmp)
		return errTooLarge(asset, limit)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		os.Remove(tmp)
		return fmt.Errorf("%w: %s (want %s, got %s)", ErrChecksum, asset, want, got)
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("ghrelease: install %s: %w", dst, err)
	}
	return nil
}
