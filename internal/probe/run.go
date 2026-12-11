package probe

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	maxRedirects   = 5
	maxBodyBytes   = 1 << 20
	maxDetailLen   = 256
	defaultTimeout = 10 * time.Second
	maxTimeout     = 30 * time.Second
)

// Result is the outcome of one probe run.
type Result struct {
	OK        bool
	LatencyMS uint32
	Detail    string
	Value     float64 // optional number (days left, packet loss %); see HasValue
	HasValue  bool
}

type runner struct {
	res   Resolver
	dial  dialFunc
	procs func(ctx context.Context) ([]string, error)
	clk   clock.Clock
	goos  string
	roots *x509.CertPool // HTTPS roots; nil means the system roots
}

var std = &runner{
	res:   net.DefaultResolver,
	dial:  (&net.Dialer{}).DialContext,
	procs: processNames,
	clk:   clock.Real(),
	goos:  runtime.GOOS,
}

// Run executes one probe with the default Runner settings. A target refused
// by the allowlist yields Result{OK: false, Detail: "blocked by agent allowlist"}.
func Run(ctx context.Context, spec *ovpv1.ProbeSpec, allow Allowlist) Result {
	return (&Runner{Allow: allow}).Run(ctx, spec)
}

func (r *runner) run(ctx context.Context, spec *ovpv1.ProbeSpec, allow Allowlist) Result {
	timeout := time.Duration(spec.GetTimeoutSec()) * time.Second
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if timeout > maxTimeout {
		timeout = maxTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	g := &guard{allow: allow, kind: spec.GetKind(), res: r.res, dial: r.dial}
	start := r.clk.Now()
	var err error
	switch spec.GetKind() {
	case KindHTTP:
		err = r.http(ctx, spec, g)
	case KindTCP:
		err = r.tcp(ctx, spec, g)
	case KindProcess:
		err = r.process(ctx, spec)
	default:
		err = fmt.Errorf("unsupported probe kind %q", validate.CleanString(spec.GetKind(), 32))
	}

	res := Result{OK: err == nil, LatencyMS: uint32(r.clk.Now().Sub(start) / time.Millisecond)}
	if err != nil {
		res.Detail = validate.CleanString(err.Error(), maxDetailLen)
		if g.blocked.Load() {
			res.Detail = errBlocked.Error()
		}
	}
	return res
}

func (r *runner) http(ctx context.Context, spec *ovpv1.ProbeSpec, g *guard) error {
	u, err := url.Parse(spec.GetTarget())
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("target must be an http or https URL")
	}
	// A dedicated transport per run: no proxy, no connection reuse, and every
	// connection (including redirect hops) goes through the guard.
	tr := &http.Transport{
		Proxy:             nil,
		DialContext:       g.DialContext,
		DisableKeepAlives: true,
	}
	if r.roots != nil {
		tr.TLSClientConfig = &tls.Config{RootCAs: r.roots, MinVersion: tls.VersionTLS12}
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", meta.Name)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if want := int(spec.GetExpectStatus()); want != 0 {
		if resp.StatusCode != want {
			return fmt.Errorf("status %d, want %d", resp.StatusCode, want)
		}
	} else if resp.StatusCode < 200 || resp.StatusCode > 399 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}

	if kw := spec.GetExpect(); kw != "" {
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
		if err != nil {
			return err
		}
		if !bytes.Contains(body, []byte(kw)) {
			return errors.New("keyword not found")
		}
	}
	return nil
}

func (r *runner) tcp(ctx context.Context, spec *ovpv1.ProbeSpec, g *guard) error {
	if _, _, err := net.SplitHostPort(spec.GetTarget()); err != nil {
		return errors.New("target must be host:port")
	}
	conn, err := g.DialContext(ctx, "tcp", spec.GetTarget())
	if err != nil {
		return err
	}
	return conn.Close()
}

func (r *runner) process(ctx context.Context, spec *ovpv1.ProbeSpec) error {
	names, err := r.procs(ctx)
	if err != nil {
		return err
	}
	want := r.normalize(spec.GetTarget())
	for _, n := range names {
		if r.normalize(n) == want {
			return nil
		}
	}
	return errors.New("process not found")
}

// normalize makes process names comparable; Windows names are
// case-insensitive and usually carry an .exe suffix.
func (r *runner) normalize(name string) string {
	if r.goos == "windows" {
		return strings.TrimSuffix(strings.ToLower(name), ".exe")
	}
	return name
}
