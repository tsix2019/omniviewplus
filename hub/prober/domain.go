package prober

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/probe"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

const (
	domainInterval   = 12 * time.Hour   // spec 5.1: one RDAP lookup every 12 hours
	domainRetry      = 15 * time.Minute // after a failed lookup
	defaultRDAPBase  = "https://rdap.org/domain/"
	defaultRDAPWait  = 10 * time.Second // when the probe has no timeout_sec
	maxRDAPWait      = 20 * time.Second // upper bound of one lookup, redirects included
	maxRDAPBody      = 1 << 20
	maxRDAPHeader    = 64 << 10
	maxRDAPRedirects = 5
)

// The failures of an RDAP lookup. Each is a fixed text: nothing an RDAP
// server sends (bodies, header values, redirect targets) reaches a result.
var (
	errRDAPNotHTTPS      = errors.New("RDAP URL is not HTTPS")
	errRDAPRedirectHTTP  = errors.New("RDAP redirected to a non-HTTPS URL")
	errRDAPRedirects     = errors.New("RDAP redirected too many times")
	errRDAPAddress       = errors.New("RDAP server address is not public")
	errRDAPTimeout       = errors.New("RDAP lookup timed out")
	errRDAPResolve       = errors.New("cannot resolve the RDAP server")
	errRDAPTLS           = errors.New("TLS connection to the RDAP server failed")
	errRDAPUnreachable   = errors.New("cannot reach the RDAP server")
	errRDAPNotFound      = errors.New("not found in RDAP (the registry may not offer RDAP)")
	errRDAPRateLimited   = errors.New("RDAP rate limit reached")
	errRDAPTooLarge      = errors.New("RDAP response is larger than 1 MiB")
	errRDAPNotJSON       = errors.New("RDAP response is not valid JSON")
	errRDAPBadDate       = errors.New("RDAP expiration date is not RFC 3339")
	errRDAPNoExpiration  = errors.New("RDAP response has no expiration event")
	errRDAPNotDomainName = errors.New("target is not a domain name")
)

func init() {
	kinds["domain"] = (*Prober).evalDomain
}

// evalDomain checks how many days the registration of a domain has left. It
// does not consult OVP_HUB_PROBE_ALLOW: the hub talks to RDAP servers, not
// to the target. The RDAP client has its own, stricter rules (rdapClient).
func (p *Prober) evalDomain(ctx context.Context, pr *store.Probe, now time.Time) outcome {
	timeout := time.Duration(pr.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = defaultRDAPWait
	}
	ctx, cancel := context.WithTimeout(ctx, min(timeout, maxRDAPWait))
	defer cancel()

	start := time.Now()
	expires, err := p.rdapExpiry(ctx, pr.Target)
	latency := uint32(time.Since(start) / time.Millisecond)
	if err != nil {
		return outcome{res: probe.Result{LatencyMS: latency, Detail: "domain: " + err.Error()}, record: true, next: domainRetry}
	}

	days := math.Floor(expires.Sub(now).Hours() / 24)
	date := expires.UTC().Format("2006-01-02")
	res := probe.Result{LatencyMS: latency, Value: days, HasValue: true}
	switch {
	case days < 0:
		res.Detail = "domain expired on " + date
	case int(days) < pr.Params.MinDays:
		res.Detail = fmt.Sprintf("domain expires in %d days (%s), below the minimum of %d", int(days), date, pr.Params.MinDays)
	default:
		res.OK = true
		res.Detail = fmt.Sprintf("domain expires in %d days (%s)", int(days), date)
	}
	return outcome{res: res, record: true, next: domainInterval}
}

// rdapExpiry asks RDAP for the expiration date of a domain registration.
// Every error it returns is one of the fixed errRDAP* values.
func (p *Prober) rdapExpiry(ctx context.Context, domain string) (time.Time, error) {
	name := strings.ToLower(strings.TrimSuffix(domain, "."))
	if !domainName(name) {
		return time.Time{}, errRDAPNotDomainName
	}
	base := p.o.RDAPBase
	if base == "" {
		base = defaultRDAPBase
	}
	if u, err := url.Parse(base); err != nil || u.Scheme != "https" || u.Host == "" {
		return time.Time{}, errRDAPNotHTTPS
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+url.PathEscape(name), nil)
	if err != nil {
		return time.Time{}, errRDAPNotHTTPS
	}
	req.Header.Set("Accept", "application/rdap+json")
	req.Header.Set("User-Agent", meta.Name)
	resp, err := p.rdapClient().Do(req) // rdap.org answers 302 to the registry's server
	if err != nil {
		return time.Time{}, rdapFailure(ctx, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return time.Time{}, errRDAPNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		return time.Time{}, errRDAPRateLimited
	case resp.StatusCode != http.StatusOK:
		return time.Time{}, fmt.Errorf("RDAP returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRDAPBody+1))
	if err != nil {
		return time.Time{}, rdapFailure(ctx, err)
	}
	if len(body) > maxRDAPBody {
		return time.Time{}, errRDAPTooLarge
	}
	var doc struct {
		Events []struct {
			Action string `json:"eventAction"`
			Date   string `json:"eventDate"`
		} `json:"events"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return time.Time{}, errRDAPNotJSON
	}
	for _, ev := range doc.Events {
		if ev.Action != "expiration" {
			continue
		}
		at, err := time.Parse(time.RFC3339, ev.Date)
		if err != nil {
			return time.Time{}, errRDAPBadDate
		}
		return at, nil
	}
	return time.Time{}, errRDAPNoExpiration
}

// rdapFailure maps an error of the HTTP client to a fixed text.
func rdapFailure(ctx context.Context, err error) error {
	var (
		dnsErr  *net.DNSError
		netErr  net.Error
		certErr *tls.CertificateVerificationError
		hostErr x509.HostnameError
		authErr x509.UnknownAuthorityError
		recErr  tls.RecordHeaderError
	)
	for _, known := range []error{errRDAPRedirectHTTP, errRDAPRedirects, errRDAPAddress} {
		if errors.Is(err, known) {
			return known
		}
	}
	switch {
	case ctx.Err() != nil, errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return errRDAPTimeout
	case errors.As(err, &dnsErr):
		return errRDAPResolve
	case errors.As(err, &certErr), errors.As(err, &hostErr), errors.As(err, &authErr), errors.As(err, &recErr):
		return errRDAPTLS
	default:
		return errRDAPUnreachable
	}
}

// rdapClient returns the HTTP client for RDAP lookups. It speaks HTTPS only,
// follows at most 5 redirects and only to https URLs, ignores proxy
// settings, and connects only to public addresses: the host name is
// resolved here and every address is checked before dialing it, so a
// redirect or a DNS answer cannot point the hub at its own loopback, its
// LAN or a cloud-metadata endpoint.
func (p *Prober) rdapClient() *http.Client {
	addrOK := p.rdapAddrOK
	if addrOK == nil {
		addrOK = func(ap netip.AddrPort) bool { return publicRDAPAddr(ap.Addr()) }
	}
	d := &rdapDialer{res: net.DefaultResolver, addrOK: addrOK}
	return &http.Client{
		Timeout: maxRDAPWait,
		Transport: &http.Transport{
			Proxy:                  nil,
			DialContext:            d.DialContext,
			TLSClientConfig:        &tls.Config{RootCAs: p.rdapRoots, MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:    10 * time.Second,
			ResponseHeaderTimeout:  maxRDAPWait,
			MaxResponseHeaderBytes: maxRDAPHeader,
			DisableKeepAlives:      true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRDAPRedirects {
				return errRDAPRedirects
			}
			if req.URL.Scheme != "https" {
				return errRDAPRedirectHTTP
			}
			return nil
		},
	}
}

// rdapDialer resolves the host itself and connects only to address literals
// it has checked, like the probe runner's guard.
type rdapDialer struct {
	res    probe.Resolver
	addrOK func(netip.AddrPort) bool
}

func (d *rdapDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := net.LookupPort(network, portStr)
	if err != nil {
		return nil, err
	}
	var ips []netip.Addr
	if ip, perr := netip.ParseAddr(host); perr == nil {
		ips = []netip.Addr{ip}
	} else if ips, err = d.res.LookupNetIP(ctx, "ip", host); err != nil {
		return nil, err
	}
	var last error = errRDAPAddress
	for _, ip := range ips {
		ap := netip.AddrPortFrom(ip.Unmap().WithZone(""), uint16(port))
		if !d.addrOK(ap) {
			continue
		}
		var nd net.Dialer
		conn, err := nd.DialContext(ctx, network, ap.String())
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

var (
	nat64     = netip.MustParsePrefix("64:ff9b::/96") // well-known NAT64 prefix: IPv4 in the last 4 bytes
	sixToFour = netip.MustParsePrefix("2002::/16")    // 6to4: IPv4 in bytes 2-5

	// Special-purpose ranges that netip's predicates do not cover.
	nonPublic = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),      // "this network"
		netip.MustParsePrefix("100.64.0.0/10"),  // shared address space (CGNAT)
		netip.MustParsePrefix("192.0.0.0/24"),   // IETF protocol assignments
		netip.MustParsePrefix("198.18.0.0/15"),  // benchmarking
		netip.MustParsePrefix("240.0.0.0/4"),    // reserved, and 255.255.255.255
		netip.MustParsePrefix("::/96"),          // IPv4-compatible (deprecated)
		netip.MustParsePrefix("64:ff9b:1::/48"), // local-use NAT64
		netip.MustParsePrefix("fec0::/10"),      // site-local (deprecated)
	}
)

// publicRDAPAddr reports whether the hub may connect to a for an RDAP lookup:
// not loopback, private, shared (CGNAT), link-local, site-local, multicast,
// unspecified, reserved, benchmarking or a cloud-metadata range
// (probe.CloudMetadata). NAT64 (64:ff9b::/96) and 6to4 (2002::/16)
// addresses are judged by the IPv4 address they carry.
func publicRDAPAddr(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if a.Is6() {
		b := a.As16()
		switch {
		case nat64.Contains(a):
			a = netip.AddrFrom4([4]byte(b[12:16]))
		case sixToFour.Contains(a):
			a = netip.AddrFrom4([4]byte(b[2:6]))
		}
	}
	if !a.IsValid() || a.IsUnspecified() || a.IsLoopback() || a.IsPrivate() || a.IsMulticast() ||
		a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsInterfaceLocalMulticast() ||
		probe.CloudMetadata(a) {
		return false
	}
	for _, p := range nonPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// domainName reports whether s looks like a lower-case ASCII domain name
// (IDNs are entered as punycode): labels of letters, digits and hyphens.
func domainName(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}
