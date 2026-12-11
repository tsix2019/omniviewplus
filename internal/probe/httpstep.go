package probe

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/tsix2019/omniviewplus/proto/meta"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// maxSteps is the largest number of steps of a multistep probe. The body and
// redirect limits (maxBodyBytes, maxRedirects) are the phase-1 constants in run.go.
const maxSteps = 8

var (
	stepMethods = map[string]bool{"GET": true, "POST": true, "PUT": true, "DELETE": true, "HEAD": true}
	readMethods = map[string]bool{"GET": true, "HEAD": true}
	stepVar     = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)
)

func init() {
	executors["http_json"] = (*Runner).runHTTPJSON
	executors["multistep"] = (*Runner).runMultistep
}

// substitute replaces every {{name}} in s with vars[name].
func substitute(s string, vars map[string]string) (string, error) {
	missing := ""
	out := stepVar.ReplaceAllStringFunc(s, func(m string) string {
		name := stepVar.FindStringSubmatch(m)[1]
		v, ok := vars[name]
		if !ok {
			if missing == "" {
				missing = name
			}
			return m
		}
		return v
	})
	if missing != "" {
		return "", fmt.Errorf("undefined variable {{%s}}", missing)
	}
	return out, nil
}

// httpClient returns a client whose every connection, including the ones made
// for redirects, goes through the phase-1 guard: it resolves the host
// itself, keeps the addresses the allowlist accepts and dials them in turn,
// never the name, so a second DNS answer cannot redirect the connection.
// Environment proxies are not used because they would hide the real
// destination.
func (r *Runner) httpClient(kind string) *http.Client {
	g := &guard{allow: r.allow(), kind: kind, res: r.resolver(), dial: (&net.Dialer{}).DialContext}
	tr := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{RootCAs: r.RootCAs, MinVersion: tls.VersionTLS12},
		DialContext:       g.DialContext,
	}
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			return nil
		},
	}
}

func stepMethod(st *ovpv1.HttpStep) string {
	if m := strings.ToUpper(st.GetMethod()); m != "" {
		return m
	}
	return http.MethodGet
}

func hasVar(s string) bool { return stepVar.MatchString(s) }

// stepUsesVariables reports whether a step reads or writes variables.
func stepUsesVariables(st *ovpv1.HttpStep) bool {
	if len(st.GetExtract()) > 0 || hasVar(st.GetUrl()) || hasVar(st.GetBody()) {
		return true
	}
	for _, v := range st.GetHeaders() {
		if hasVar(v) {
			return true
		}
	}
	return false
}

// checkStep applies the step policy before anything is sent. Always: a
// known method, and a URL without credentials whose scheme and host hold no
// variable (D10, D13). Without AllowWrite (the local probe_write opt-in,
// D7 and D11): only GET and HEAD, no body, no extract and no variables, so
// a probe can neither write to a service nor carry a value read from one
// service to another.
func (r *Runner) checkStep(st *ovpv1.HttpStep) error {
	method := stepMethod(st)
	if !stepMethods[method] {
		return fmt.Errorf("unsupported method %s", method)
	}
	if _, err := validate.StepURL(st.GetUrl()); err != nil {
		return err
	}
	for k := range st.GetHeaders() {
		if !validate.StepHeaderAllowed(k) {
			return fmt.Errorf("header %s not allowed", k)
		}
	}
	if r.AllowWrite {
		return nil
	}
	if !readMethods[method] {
		return fmt.Errorf("blocked by %s: method %s not allowed (probe_write is off)", r.blockedBy(), method)
	}
	if st.GetBody() != "" {
		return fmt.Errorf("blocked by %s: request body not allowed (probe_write is off)", r.blockedBy())
	}
	if stepUsesVariables(st) {
		return fmt.Errorf("blocked by %s: variables not allowed (probe_write is off)", r.blockedBy())
	}
	return nil
}

// stepTarget substitutes the variables of a step URL and checks the result
// again: the scheme and host must be the ones written in the step and the
// URL must carry no credentials. With vars == nil the URL is used as
// written.
func stepTarget(raw string, vars map[string]string) (string, error) {
	invalidURL := errors.New("invalid url")
	tmpl, err := url.Parse(raw)
	if err != nil || strings.Contains(tmpl.Scheme+tmpl.Host, "{{") {
		return "", invalidURL
	}
	target := raw
	if vars != nil {
		if target, err = substitute(raw, vars); err != nil {
			return "", err
		}
	}
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.Scheme != tmpl.Scheme || u.Host != tmpl.Host {
		return "", invalidURL
	}
	if u.User != nil {
		return "", errors.New("invalid url: credentials are not allowed in the url")
	}
	return target, nil
}

func substituteIf(s string, vars map[string]string) (string, error) {
	if vars == nil {
		return s, nil
	}
	return substitute(s, vars)
}

// requestError strips what a failed request reports about its target: the
// URL can hold extracted values, and a redirect target and the host name of
// a failed lookup can come from a response.
func requestError(err error) error {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) || errors.Is(err, errNoAddresses) {
		return errors.New("dns lookup failed")
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// doStep runs one HTTP step and stores extracted variables in vars; with
// vars == nil nothing is substituted. Multistep callers run checkStep on
// every step first. Its errors report the status, the size and the
// expectation that failed, never response content (D7): probe details
// travel to the hub and are shown to every viewer.
func (r *Runner) doStep(ctx context.Context, c *http.Client, st *ovpv1.HttpStep, vars map[string]string) error {
	method := stepMethod(st)
	target, err := stepTarget(st.GetUrl(), vars)
	if err != nil {
		return err
	}
	body, err := substituteIf(st.GetBody(), vars)
	if err != nil {
		return err
	}
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return errors.New("invalid url")
	}
	req.Header.Set("User-Agent", meta.Name)
	for k, v := range st.GetHeaders() {
		sv, err := substituteIf(v, vars)
		if err != nil {
			return err
		}
		req.Header.Set(k, sv)
	}

	resp, err := c.Do(req)
	if err != nil {
		return requestError(err)
	}
	defer resp.Body.Close()

	// The status comes first; the body is read only when something needs
	// it, so a bad status fails at once as in the phase-1 http probe.
	size := ""
	if resp.ContentLength >= 0 {
		size = fmt.Sprintf(" (%d bytes)", resp.ContentLength)
	}
	if want := int(st.GetExpectStatus()); want != 0 {
		if resp.StatusCode != want {
			return fmt.Errorf("status %d, want %d%s", resp.StatusCode, want, size)
		}
	} else if resp.StatusCode < 200 || resp.StatusCode > 399 {
		return fmt.Errorf("status %d%s", resp.StatusCode, size)
	}
	if st.GetExpect() == "" && st.GetJsonPath() == "" && len(st.GetExtract()) == 0 {
		return nil
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return fmt.Errorf("read body: %w", requestError(err))
	}
	mismatch := func(what string) error {
		return fmt.Errorf("%s (status %d, %d bytes)", what, resp.StatusCode, len(data))
	}
	if kw := st.GetExpect(); kw != "" && !bytes.Contains(data, []byte(kw)) {
		return mismatch("keyword not found")
	}
	if st.GetJsonPath() == "" && len(st.GetExtract()) == 0 {
		return nil
	}
	// One decode serves the condition and every extract rule.
	doc, err := decodeJSON(data)
	if err != nil {
		return mismatch(err.Error())
	}
	if p := st.GetJsonPath(); p != "" {
		if err := evalDoc(doc, p, st.GetJsonExpect()); err != nil {
			return mismatch(err.Error()) // never quotes the body
		}
	}
	for name, p := range st.GetExtract() {
		v, err := extractDoc(doc, p)
		if err != nil {
			return fmt.Errorf("extract %s: %w", name, err)
		}
		vars[name] = v
	}
	return nil
}

// runHTTPJSON runs an http probe that carries a JSON condition as one GET step.
func (r *Runner) runHTTPJSON(ctx context.Context, spec *ovpv1.ProbeSpec) Result {
	step := &ovpv1.HttpStep{
		Method:       http.MethodGet,
		Url:          spec.GetTarget(),
		ExpectStatus: spec.GetExpectStatus(),
		Expect:       spec.GetExpect(),
		JsonPath:     spec.GetJsonPath(),
		JsonExpect:   spec.GetJsonExpect(),
	}
	if err := r.doStep(ctx, r.httpClient("http"), step, nil); err != nil {
		return r.fail("http", err)
	}
	return Result{OK: true}
}

func (r *Runner) runMultistep(ctx context.Context, spec *ovpv1.ProbeSpec) Result {
	steps := spec.GetSteps()
	if len(steps) < 1 || len(steps) > maxSteps {
		return Result{Detail: fmt.Sprintf("multistep: needs 1-%d steps, got %d", maxSteps, len(steps))}
	}
	// Check every step first: a probe with a refused step sends nothing.
	for i, st := range steps {
		if err := r.checkStep(st); err != nil {
			return Result{Detail: fmt.Sprintf("step %d: %s", i+1, err)}
		}
	}
	client := r.httpClient("multistep")
	vars := map[string]string{}
	for i, st := range steps {
		if err := r.doStep(ctx, client, st, vars); err != nil {
			return r.fail(fmt.Sprintf("step %d", i+1), err)
		}
	}
	return Result{OK: true}
}
