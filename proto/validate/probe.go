package validate

import (
	"errors"
	"math"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// Probe limits.
const (
	MinProbeIntervalSec = 10
	MaxProbeIntervalSec = 3600
	MinProbeTimeoutSec  = 1
	MaxProbeTimeoutSec  = 30

	MaxProbeSteps    = 8        // steps of a multistep probe
	MaxProbeCount    = 10       // echo requests of one icmp run
	MaxProbeMinDays  = 3650     // tls: largest accepted min_days
	MaxProbeStepBody = 64 << 10 // request body of one step

	// MaxMultistepBytes caps the text all steps of one multistep probe carry
	// (methods, URLs, header names and values, bodies, expectations, extract
	// rules). A Config frame must stay below MaxFrameBytes; without a cap
	// per probe, eight steps with full bodies and headers would not fit in
	// a frame on their own.
	MaxMultistepBytes = 64 << 10

	maxProbeTarget   = 1024
	maxProbeExpect   = 256
	maxProbeJSONPath = 256
	maxProcessName   = 255
	maxDNSServer     = 255
	maxStepHeaders   = 32
	maxStepExtract   = 16
	maxHeaderName    = 128
	maxHeaderValue   = 4096
	minExpectStatus  = 100
	maxExpectStatus  = 599
)

var (
	probeDNSTypes    = map[string]bool{"A": true, "AAAA": true, "CNAME": true, "MX": true, "TXT": true, "NS": true}
	probeHTTPMethods = map[string]bool{"GET": true, "POST": true, "PUT": true, "DELETE": true, "HEAD": true}
	probeVarName     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,31}$`)
)

// ProbeSpec sanitises p in place and checks it. It returns an error when the
// kind is unknown, the target does not fit the kind, or a number is out of
// range. Out-of-range numbers are rejected, not clamped, so that the API can
// report them to the user.
//
// Targets: http needs an absolute http:// or https:// URL; tcp and tls need
// host:port; process needs a bare process name; icmp needs a host name or IP;
// dns needs a domain name; container needs a container name; multistep needs
// an empty target and 1-8 steps. domain and push are hub-only kinds and are
// rejected here because they are never sent to an agent.
func ProbeSpec(p *ovpv1.ProbeSpec) error {
	if p == nil {
		return invalid("probe: nil message")
	}
	p.Kind = CleanString(p.Kind, maxToken)
	p.Target = CleanString(p.Target, maxProbeTarget)
	p.Expect = CleanString(p.Expect, maxProbeExpect)
	p.JsonPath = CleanString(p.JsonPath, maxProbeJSONPath)
	p.JsonExpect = CleanString(p.JsonExpect, maxProbeExpect)
	p.DnsType = strings.ToUpper(CleanString(p.DnsType, maxToken))
	p.DnsServer = CleanString(p.DnsServer, maxDNSServer)

	if p.Kind != "multistep" {
		p.Steps = nil
		if p.Target == "" {
			return invalid("probe: empty target")
		}
	}
	switch p.Kind {
	case "http":
		if !probeHTTPURL(p.Target) {
			return invalid("probe: http target must be an http:// or https:// URL")
		}
	case "tcp", "tls":
		if err := probeHostPort(p.Kind, p.Target); err != nil {
			return err
		}
	case "process":
		if strings.ContainsAny(p.Target, `/\`) || len(p.Target) > maxProcessName {
			return invalid("probe: process target must be a process name without a path")
		}
	case "icmp":
		if strings.ContainsAny(p.Target, " /") || probeHasPort(p.Target) {
			return invalid("probe: icmp target must be a host name or an IP address")
		}
		if p.Count > MaxProbeCount {
			return invalid("probe: count %d out of range 0-%d", p.Count, MaxProbeCount)
		}
	case "dns":
		if strings.ContainsAny(p.Target, " /") {
			return invalid("probe: dns target must be a domain name")
		}
		if p.DnsType != "" && !probeDNSTypes[p.DnsType] {
			return invalid("probe: unknown dns_type %q", p.DnsType)
		}
		if p.DnsServer != "" {
			if _, _, err := DNSServer(p.DnsServer); err != nil {
				return err
			}
		}
	case "container":
		// The pattern of the containers collector and the Docker client, so a
		// probe is never accepted for a name the agent would refuse.
		if !ContainerName(p.Target) {
			return invalid("probe: container target must be a container name")
		}
	case "multistep":
		if p.Target != "" {
			return invalid("probe: multistep target must be empty")
		}
		if len(p.Steps) < 1 || len(p.Steps) > MaxProbeSteps {
			return invalid("probe: multistep needs 1-%d steps, got %d", MaxProbeSteps, len(p.Steps))
		}
		for i, st := range p.Steps {
			if err := probeStep(i+1, st); err != nil {
				return err
			}
		}
		if n := multistepBytes(p); n > MaxMultistepBytes {
			return invalid("probe: multistep steps hold %d bytes, limit %d", n, MaxMultistepBytes)
		}
	default:
		return invalid("probe: unknown kind %q", p.Kind)
	}

	if p.JsonPath == "" && p.JsonExpect != "" {
		return invalid("probe: json_expect needs json_path")
	}
	if p.MinDays > MaxProbeMinDays {
		return invalid("probe: min_days %d out of range 0-%d", p.MinDays, MaxProbeMinDays)
	}
	if p.IntervalSec < MinProbeIntervalSec || p.IntervalSec > MaxProbeIntervalSec {
		return invalid("probe: interval_sec %d out of range %d-%d", p.IntervalSec, MinProbeIntervalSec, MaxProbeIntervalSec)
	}
	if p.TimeoutSec < MinProbeTimeoutSec || p.TimeoutSec > MaxProbeTimeoutSec {
		return invalid("probe: timeout_sec %d out of range %d-%d", p.TimeoutSec, MinProbeTimeoutSec, MaxProbeTimeoutSec)
	}
	if !probeStatus(p.ExpectStatus) {
		return invalid("probe: expect_status %d must be 0 or %d-%d", p.ExpectStatus, minExpectStatus, maxExpectStatus)
	}
	return nil
}

// ProbeResultValue normalises the optional value of a probe result: a value
// without has_value is cleared, and a NaN or infinite value is dropped.
func ProbeResultValue(r *ovpv1.ProbeResult) {
	if r.HasValue && (math.IsNaN(r.Value) || math.IsInf(r.Value, 0)) {
		r.HasValue = false
	}
	if !r.HasValue {
		r.Value = 0
	}
}

func probeStatus(code uint32) bool {
	return code == 0 || (code >= minExpectStatus && code <= maxExpectStatus)
}

func probeHTTPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}

func probeHostPort(kind, target string) error {
	host, port, err := net.SplitHostPort(target)
	if err != nil || host == "" {
		return invalid("probe: %s target must be host:port", kind)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return invalid("probe: %s port must be 1-65535", kind)
	}
	return nil
}

// DNSServer splits a dns probe's dns_server ("host", "host:port", an IPv6
// address, "[v6]" or "[v6]:port") into a host and a port; the port defaults
// to 53 and must be 1-65535. The agent uses it again before querying.
func DNSServer(s string) (host, port string, err error) {
	host, port, err = net.SplitHostPort(s)
	if err != nil {
		host, port = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]"), "53"
	}
	if host == "" || strings.ContainsAny(host, " /\\[]") ||
		(strings.Contains(host, ":") && net.ParseIP(host) == nil) {
		return "", "", invalid("probe: dns_server must be a host, an IP address or host:port")
	}
	if !digitsOnly(port) {
		return "", "", invalid("probe: dns_server port must be 1-65535")
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", "", invalid("probe: dns_server port must be 1-65535")
	}
	return host, port, nil
}

func digitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// probeHasPort reports whether s looks like host:port (and is not a bare IPv6 address).
func probeHasPort(s string) bool {
	if net.ParseIP(s) != nil {
		return false
	}
	_, _, err := net.SplitHostPort(s)
	return err == nil
}

// multistepBytes is the number of bytes of text the steps of p carry.
func multistepBytes(p *ovpv1.ProbeSpec) int {
	n := 0
	for _, st := range p.GetSteps() {
		n += len(st.GetMethod()) + len(st.GetUrl()) + len(st.GetBody()) +
			len(st.GetExpect()) + len(st.GetJsonPath()) + len(st.GetJsonExpect())
		for k, v := range st.GetHeaders() {
			n += len(k) + len(v)
		}
		for k, v := range st.GetExtract() {
			n += len(k) + len(v)
		}
	}
	return n
}

// StepURL checks the URL of a multistep step as written, before variables
// are substituted: it must be an absolute http:// or https:// URL without
// credentials, and its scheme and host (with port) must not contain a
// {{variable}}. Variables may appear in the path and the query only, so a
// step can never choose its destination, or a DNS name to look up, from a
// value it read from a response.
func StepURL(s string) (*url.URL, error) {
	authority := s
	if i := strings.Index(s, "://"); i >= 0 {
		rest := s[i+3:]
		end := strings.IndexAny(rest, "/?#")
		if end < 0 {
			end = len(rest)
		}
		authority = s[:i+3+end]
	}
	if strings.Contains(authority, "{{") {
		return nil, errors.New("invalid url: variables are not allowed in the scheme or host")
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, errors.New("invalid url: must be an http:// or https:// URL")
	}
	if u.User != nil {
		return nil, errors.New("invalid url: credentials are not allowed in the url")
	}
	return u, nil
}

// deniedStepHeaders are request headers a step may not set: they frame or
// route the request, or change the method the server acts on. Proxy-* is
// refused as a prefix.
var deniedStepHeaders = map[string]bool{
	"host": true, "connection": true, "upgrade": true, "transfer-encoding": true,
	"content-length": true, "keep-alive": true, "te": true, "trailer": true,
	"x-http-method-override": true, "x-http-method": true, "x-method-override": true,
}

// StepHeaderAllowed reports whether a multistep step may set the request
// header name (case-insensitive).
func StepHeaderAllowed(name string) bool {
	n := strings.ToLower(name)
	return !deniedStepHeaders[n] && !strings.HasPrefix(n, "proxy-")
}

func probeStep(n int, st *ovpv1.HttpStep) error {
	if st == nil {
		return invalid("probe: step %d is empty", n)
	}
	st.Method = strings.ToUpper(CleanString(st.Method, maxToken))
	if st.Method == "" {
		st.Method = "GET"
	}
	if !probeHTTPMethods[st.Method] {
		return invalid("probe: step %d: unsupported method %q", n, st.Method)
	}
	st.Url = CleanString(st.Url, maxProbeTarget)
	if _, err := StepURL(st.Url); err != nil {
		return invalid("probe: step %d: %v", n, err)
	}
	if len(st.Body) > MaxProbeStepBody {
		return invalid("probe: step %d: body larger than %d bytes", n, MaxProbeStepBody)
	}
	st.Expect = CleanString(st.Expect, maxProbeExpect)
	st.JsonPath = CleanString(st.JsonPath, maxProbeJSONPath)
	st.JsonExpect = CleanString(st.JsonExpect, maxProbeExpect)
	if st.JsonPath == "" && st.JsonExpect != "" {
		return invalid("probe: step %d: json_expect needs json_path", n)
	}
	if !probeStatus(st.ExpectStatus) {
		return invalid("probe: step %d: expect_status %d must be 0 or %d-%d", n, st.ExpectStatus, minExpectStatus, maxExpectStatus)
	}
	if len(st.Headers) > maxStepHeaders {
		return invalid("probe: step %d: more than %d headers", n, maxStepHeaders)
	}
	for k, v := range st.Headers {
		if k == "" || k != CleanString(k, maxHeaderName) || strings.ContainsAny(k, " :") || v != CleanString(v, maxHeaderValue) ||
			!StepHeaderAllowed(k) {
			return invalid("probe: step %d: invalid header %q", n, k)
		}
	}
	if len(st.Extract) > maxStepExtract {
		return invalid("probe: step %d: more than %d extracted variables", n, maxStepExtract)
	}
	for name, path := range st.Extract {
		if !probeVarName.MatchString(name) {
			return invalid("probe: step %d: invalid variable name %q", n, name)
		}
		if path == "" || len(path) > maxProbeJSONPath || path != CleanString(path, maxProbeJSONPath) {
			return invalid("probe: step %d: invalid json path for variable %q", n, name)
		}
	}
	return nil
}
