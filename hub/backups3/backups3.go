// Package backups3 copies local database backups to S3-compatible storage and
// prunes old copies.
package backups3

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/internal/probe"
)

// Bounds on one call. Variables so that tests can lower them.
var (
	// uploadTimeout bounds an Upload; the caller's own deadline wins when it
	// is earlier.
	uploadTimeout = 2 * time.Hour
	// pruneTimeout bounds a Prune (listing and deletes).
	pruneTimeout = 10 * time.Minute
	// maxUploadBytes refuses local files larger than this.
	maxUploadBytes int64 = 256 << 30
	// maxListedObjects bounds the objects one Prune reads from the listing,
	// so a broken or hostile server cannot make it grow without end.
	maxListedObjects = 100_000
)

// maxErrRunes bounds the length of an error message.
const maxErrRunes = 300

// Config mirrors the backup.s3.* settings.
type Config struct {
	Endpoint  string
	Region    string
	Bucket    string
	Prefix    string
	AccessKey string
	SecretKey string
	Keep      int
	// AllowHTTP accepts a plain http endpoint on any host (s3_allow_http,
	// decision D27). Without it, http is accepted only for loopback hosts.
	AllowHTTP bool
}

// Enabled reports whether the operator configured S3 at all. A partly filled
// configuration counts as enabled so that Validate can say what is missing.
func (c Config) Enabled() bool { return c.Endpoint != "" || c.Bucket != "" }

// PartlySet reports settings that leave S3 off although the operator wrote
// some of them: keys, region or prefix without endpoint and bucket.
func (c Config) PartlySet() bool {
	return !c.Enabled() && (c.AccessKey != "" || c.SecretKey != "" || c.Region != "" || c.Prefix != "")
}

// PlainHTTPRemote reports an http endpoint on a host that is not loopback:
// the case that needs AllowHTTP, where the backups travel unencrypted.
func (c Config) PlainHTTPRemote() bool {
	s := strings.TrimSpace(c.Endpoint)
	if !strings.Contains(s, "://") {
		return false // no scheme means https
	}
	u, err := url.Parse(s)
	return err == nil && strings.EqualFold(u.Scheme, "http") && u.Hostname() != "" && !isLoopbackHost(u.Hostname())
}

// Validate checks the configuration. Its errors never repeat the endpoint as
// written, because it could carry user info.
func (c Config) Validate() error {
	if _, _, err := parseEndpoint(c.Endpoint, c.AllowHTTP); err != nil {
		return err
	}
	if c.Bucket == "" {
		return errors.New("backup.s3.bucket is required")
	}
	if c.AccessKey == "" || c.SecretKey == "" {
		return errors.New("backup.s3.access_key and backup.s3.secret_key are required")
	}
	if c.Keep < 1 {
		return errors.New("backup.s3.keep must be at least 1")
	}
	return nil
}

// redacted is c with the keys replaced, for printing.
func (c Config) redacted() map[string]any {
	mask := func(s string) string {
		if s == "" {
			return ""
		}
		return "********"
	}
	return map[string]any{
		"endpoint": config.RedactEndpoint(c.Endpoint), "region": c.Region, "bucket": c.Bucket, "prefix": c.Prefix,
		"access_key": mask(c.AccessKey), "secret_key": mask(c.SecretKey), "keep": c.Keep,
	}
}

// String keeps the keys out of fmt's %v, %+v and %s.
func (c Config) String() string {
	r := c.redacted()
	return fmt.Sprintf("{endpoint:%s region:%s bucket:%s prefix:%s access_key:%s secret_key:%s keep:%d}",
		r["endpoint"], r["region"], r["bucket"], r["prefix"], r["access_key"], r["secret_key"], c.Keep)
}

// GoString keeps the keys out of fmt's %#v.
func (c Config) GoString() string { return "backups3.Config" + c.String() }

// LogValue keeps the keys out of logs.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("endpoint", config.RedactEndpoint(c.Endpoint)),
		slog.String("region", c.Region),
		slog.String("bucket", c.Bucket),
		slog.String("prefix", c.Prefix),
		slog.Bool("access_key_set", c.AccessKey != ""),
		slog.Bool("secret_key_set", c.SecretKey != ""),
		slog.Int("keep", c.Keep),
	)
}

// parseEndpoint accepts "https://host[:port]", "host[:port]" (HTTPS) or, for
// a loopback host, "http://host[:port]", and returns what minio.New expects:
// the bare host and whether to use TLS. Plain http to any other host would
// send the backup (the whole database) in clear, so it needs the explicit
// opt-in allowHTTP (s3_allow_http, decision D27). Literal cloud-metadata
// addresses are refused here; host names that resolve to them are refused
// when dialling.
func parseEndpoint(raw string, allowHTTP bool) (host string, secure bool, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false, errors.New("backup.s3.endpoint is required")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.Opaque != "" {
		return "", false, errors.New("backup.s3.endpoint is not a host or URL")
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		strings.Contains(s, "#") || u.User != nil {
		return "", false, errors.New("backup.s3.endpoint must be only scheme, host and port")
	}
	if a, err := netip.ParseAddr(u.Hostname()); err == nil && probe.CloudMetadata(a) {
		return "", false, errors.New("backup.s3.endpoint must not be a cloud metadata address")
	}
	switch u.Scheme {
	case "https":
		return u.Host, true, nil
	case "http":
		if !allowHTTP && !isLoopbackHost(u.Hostname()) {
			return "", false, errors.New("backup.s3.endpoint must use https; http is allowed only for localhost and loopback addresses unless s3_allow_http is set")
		}
		return u.Host, false, nil
	}
	return "", false, errors.New("backup.s3.endpoint: scheme must be https (or http for a loopback host)")
}

// isLoopbackHost reports whether host (without port or brackets) is
// localhost or a loopback address (127.0.0.0/8, ::1).
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// errMetadataAddr is returned when a connection would go to a cloud-metadata
// address (probe.CloudMetadata), e.g. through a host name resolving there.
var errMetadataAddr = errors.New("backups3: refusing to connect to a cloud metadata address")

// newTransport is minio-go's default transport with a dialer that refuses
// cloud-metadata addresses after name resolution. Redirects are never
// followed: minio-go's http.Client returns http.ErrUseLastResponse.
func newTransport(secure bool) (*http.Transport, error) {
	tr, err := minio.DefaultTransport(secure)
	if err != nil {
		return nil, err
	}
	d := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return errMetadataAddr
			}
			a, err := netip.ParseAddr(host)
			if err != nil || probe.CloudMetadata(a) {
				return errMetadataAddr
			}
			return nil
		},
	}
	tr.DialContext = d.DialContext
	return tr, nil
}

func normalizePrefix(p string) string {
	p = strings.Trim(strings.TrimSpace(p), "/")
	if p == "" {
		return ""
	}
	return p + "/"
}

// backupName matches the local backup file names of phase-1 spec 8.6; the
// group is the UTC time, in backupLayout.
var backupName = regexp.MustCompile(`^ovp-(\d{8}-\d{6})\.db$`)

// backupLayout is the time layout inside a backup name (as hub/maintenance).
const backupLayout = "20060102-150405"

// backupTime returns the time encoded in a backup name, parsed as phase-1
// ListBackups does; ok is false for a name that is not a backup name or not a
// valid time.
func backupTime(name string) (t time.Time, ok bool) {
	m := backupName.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation(backupLayout, m[1], time.UTC)
	return t, err == nil
}

// Client uploads and prunes backups in one bucket and prefix.
type Client struct {
	mc     *minio.Client
	bucket string
	prefix string
	keep   int
	// scrub removes the credentials and the endpoint from error text. It is
	// a pointer, so printing a Client never prints what it replaces.
	scrub *strings.Replacer
}

// New validates cfg and builds a client. A nil transport uses minio-go's
// default transport, with a dialer that refuses cloud-metadata addresses.
func New(cfg Config, transport http.RoundTripper) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	host, secure, err := parseEndpoint(cfg.Endpoint, cfg.AllowHTTP)
	if err != nil {
		return nil, err
	}
	if transport == nil {
		tr, err := newTransport(secure)
		if err != nil {
			return nil, fmt.Errorf("backup.s3: %w", err)
		}
		transport = tr
	}
	c := &Client{
		bucket: cfg.Bucket,
		prefix: normalizePrefix(cfg.Prefix),
		keep:   cfg.Keep,
		scrub:  newScrubber(host, strings.TrimSpace(cfg.Endpoint), cfg.AccessKey, cfg.SecretKey),
	}
	mc, err := minio.New(host, &minio.Options{
		Creds:     credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure:    secure,
		Region:    cfg.Region,
		Transport: transport,
	})
	if err != nil {
		return nil, c.wrap("backup.s3", err)
	}
	c.mc = mc
	return c, nil
}

// newScrubber returns a replacer of every given string, raw and URL-escaped,
// by "***". Longest first, so at any position the longest match wins and a
// shorter string that is a prefix of a longer one cannot leave a rest behind.
func newScrubber(secrets ...string) *strings.Replacer {
	seen := map[string]bool{}
	var olds []string
	for _, s := range secrets {
		for _, form := range []string{s, url.QueryEscape(s), url.PathEscape(s)} {
			if form != "" && !seen[form] {
				seen[form] = true
				olds = append(olds, form)
			}
		}
	}
	sort.SliceStable(olds, func(i, j int) bool { return len(olds[i]) > len(olds[j]) })
	pairs := make([]string, 0, 2*len(olds))
	for _, o := range olds {
		pairs = append(pairs, o, "***")
	}
	return strings.NewReplacer(pairs...)
}

// opError is an error whose text has been made safe to log, audit and show:
// one line without control characters, the credentials and the endpoint
// replaced by "***", at most maxErrRunes characters. It unwraps only to a
// context error, so callers can still tell a timeout or a cancel.
type opError struct {
	msg   string
	cause error
}

func (e *opError) Error() string { return e.msg }
func (e *opError) Unwrap() error { return e.cause }

// wrap turns err from minio-go or the file system into an opError. An S3
// error response keeps its code and HTTP status; its message is server text.
func (c *Client) wrap(op string, err error) error {
	text := err.Error()
	if er := minio.ToErrorResponse(err); er.Code != "" {
		text = fmt.Sprintf("%s (http %d): %s", er.Code, er.StatusCode, er.Message)
	}
	// Line breaks to spaces, then drop control characters, so a secret split
	// by one is reassembled before the scrub; the cut comes last.
	text = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(text)
	text = display.Clean(text, len(text)+1)
	text = display.Clean(c.scrub.Replace(op+": "+text), maxErrRunes)
	var cause error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		cause = context.DeadlineExceeded
	case errors.Is(err, context.Canceled):
		cause = context.Canceled
	}
	return &opError{msg: "backups3: " + text, cause: cause}
}

// ObjectKey returns the object key for a backup file name.
func (c *Client) ObjectKey(name string) string { return c.prefix + name }

// Upload stores the local file under the same name. The file is streamed
// (single PUT up to 16 MiB, parallel multipart parts read with ReadAt
// above), never read into memory whole; it must be a regular file of at most
// maxUploadBytes, and the upload is bounded by uploadTimeout.
func (c *Client) Upload(ctx context.Context, filePath, name string) error {
	if !backupName.MatchString(name) {
		return fmt.Errorf("backups3: unexpected backup name %q", display.Clean(name, 100))
	}
	ctx, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()

	// The path itself must be a regular file (no symbolic link), and what
	// was opened must still be that file.
	fi, err := os.Lstat(filePath)
	if err != nil {
		return c.wrap("upload", err)
	}
	if !fi.Mode().IsRegular() {
		return errors.New("backups3: upload: the backup is not a regular file")
	}
	f, err := os.Open(filePath)
	if err != nil {
		return c.wrap("upload", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return c.wrap("upload", err)
	}
	if !st.Mode().IsRegular() || !os.SameFile(fi, st) {
		return errors.New("backups3: upload: the backup file changed while it was opened")
	}
	if st.Size() > maxUploadBytes {
		return fmt.Errorf("backups3: upload: the backup is %d bytes, over the %d byte limit", st.Size(), maxUploadBytes)
	}
	// *os.File is an io.ReaderAt, so minio-go uploads sections of it.
	if _, err := c.mc.PutObject(ctx, c.bucket, c.ObjectKey(name), f, st.Size(),
		minio.PutObjectOptions{ContentType: "application/vnd.sqlite3"}); err != nil {
		return c.wrap("upload", err)
	}
	return nil
}

// Prune deletes all but the newest Keep backups under the prefix and returns
// the removed file names, newest first. Only keys made of exactly the prefix
// and a backup file name with a valid time are candidates, whatever the
// listing returns: objects that do not look like backups, nested keys and
// keys outside the prefix are never touched, and a key listed twice counts
// once. fresh (the name just uploaded; "" for none) is never deleted, even
// when objects named later push it out of Keep.
func (c *Client) Prune(ctx context.Context, fresh string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, pruneTimeout)
	defer cancel() // also stops the listing goroutine if we return early

	type backup struct {
		name string
		at   time.Time
	}
	seen := map[string]bool{}
	var backups []backup
	listed := 0
	for obj := range c.mc.ListObjects(ctx, c.bucket, minio.ListObjectsOptions{Prefix: c.prefix + "ovp-", Recursive: true}) {
		if obj.Err != nil {
			return nil, c.wrap("list", obj.Err)
		}
		if listed++; listed > maxListedObjects {
			return nil, fmt.Errorf("backups3: list: more than %d objects under the prefix; nothing was deleted", maxListedObjects)
		}
		name, ok := strings.CutPrefix(obj.Key, c.prefix)
		if !ok || seen[name] {
			continue
		}
		at, ok := backupTime(name)
		if !ok {
			continue
		}
		seen[name] = true
		backups = append(backups, backup{name, at})
	}
	sort.SliceStable(backups, func(i, j int) bool { // newest first
		if !backups[i].at.Equal(backups[j].at) {
			return backups[i].at.After(backups[j].at)
		}
		return backups[i].name > backups[j].name
	})

	var removed []string
	var firstErr error
	for _, b := range backups[min(c.keep, len(backups)):] {
		if b.name == fresh {
			continue // never prune the backup just uploaded
		}
		if err := c.mc.RemoveObject(ctx, c.bucket, c.ObjectKey(b.name), minio.RemoveObjectOptions{}); err != nil {
			if firstErr == nil {
				firstErr = c.wrap("delete "+c.ObjectKey(b.name), err)
			}
			continue
		}
		removed = append(removed, b.name)
	}
	return removed, firstErr
}
