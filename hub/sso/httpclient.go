package sso

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"github.com/tsix2019/omniviewplus/internal/probe"
)

const (
	// idpTimeout bounds every call to the identity provider.
	idpTimeout = 10 * time.Second
	// maxIdPBody caps each response body read from the identity provider.
	// go-oidc reads the discovery document and the JWKS with an unbounded
	// io.ReadAll; real documents are a few KiB.
	maxIdPBody = 1 << 20
)

var (
	errMetadataAddress = errors.New("sso: refusing to connect to a cloud metadata address")
	errBodyTooLarge    = fmt.Errorf("sso: identity provider response larger than %d bytes", maxIdPBody)
)

// newHTTPClient returns the client used to reach the identity provider when
// Options.HTTPClient is nil (A5-1). The discovery document names the JWKS
// and token endpoints, so the hub contacts hosts the admin never typed:
//   - redirects are never followed (discovery and JWKS must come from the
//     URL asked for, and the token request carries the client secret);
//   - every response body is capped at maxIdPBody;
//   - connections to the cloud metadata ranges (probe.CloudMetadata, the
//     single list of decisions D8/D15) are refused, checked on the address
//     actually dialled, so a name that resolves there is refused too.
//
// A proxy from the environment (HTTPS_PROXY) is honoured; the dial check
// then sees the proxy, so the request URL is also checked when its host is
// an IP literal.
func newHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: idpTimeout, KeepAlive: 30 * time.Second, Control: refuseMetadataDial}
	tr := &http.Transport{
		Proxy:                  http.ProxyFromEnvironment,
		DialContext:            dialer.DialContext,
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           10,
		IdleConnTimeout:        90 * time.Second,
		TLSHandshakeTimeout:    idpTimeout,
		ResponseHeaderTimeout:  idpTimeout,
		ExpectContinueTimeout:  time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
	return &http.Client{
		Timeout:       idpTimeout,
		Transport:     cappedTransport{next: tr, max: maxIdPBody},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// refuseMetadataDial is a net.Dialer Control: address is the IP and port
// about to be connected.
func refuseMetadataDial(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("sso: dial %q: not an IP address", address)
	}
	if probe.CloudMetadata(a) {
		return errMetadataAddress
	}
	return nil
}

// cappedTransport refuses metadata IP literals in the URL and caps every
// response body.
type cappedTransport struct {
	next http.RoundTripper
	max  int64
}

func (t cappedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if a, err := netip.ParseAddr(req.URL.Hostname()); err == nil && probe.CloudMetadata(a) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, errMetadataAddress
	}
	resp, err := t.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = &cappedBody{rc: resp.Body, left: t.max}
	return resp, nil
}

// cappedBody returns errBodyTooLarge instead of reading past its limit, so
// an oversized document fails instead of being silently cut.
type cappedBody struct {
	rc   io.ReadCloser
	left int64
}

func (b *cappedBody) Read(p []byte) (int, error) {
	if b.left <= 0 {
		var one [1]byte
		n, err := b.rc.Read(one[:])
		if n > 0 {
			return 0, errBodyTooLarge
		}
		return 0, err
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.rc.Read(p)
	b.left -= int64(n)
	return n, err
}

func (b *cappedBody) Close() error { return b.rc.Close() }
