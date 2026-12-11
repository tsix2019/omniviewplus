package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"math"
	"net"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func init() {
	executors["tls"] = (*Runner).runTLS
}

// runTLS connects to host:port, completes a TLS handshake and checks the
// certificate chain, the host name and the days left against min_days. The
// days left of the leaf certificate are reported as the value whenever the
// server sent a certificate, also when the checks fail.
func (r *Runner) runTLS(ctx context.Context, spec *ovpv1.ProbeSpec) Result {
	host, port, err := net.SplitHostPort(spec.GetTarget())
	if err != nil || host == "" || port == "" {
		return Result{Detail: "tls: target must be host:port"}
	}
	// The guard resolves the host itself, keeps the addresses the allowlist
	// accepts and dials them in turn, never the name.
	g := &guard{allow: r.allow(), kind: "tls", res: r.resolver(), dial: (&net.Dialer{}).DialContext}
	raw, err := g.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return r.fail("tls", err)
	}
	defer raw.Close()

	// The chain is verified by hand below instead of by the handshake, for two
	// reasons: verification must use the injected clock, and the days left
	// must be reported even when the chain is not valid.
	conn := tls.Client(raw, &tls.Config{ServerName: host, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12})
	if err := conn.HandshakeContext(ctx); err != nil {
		return Result{Detail: "tls: handshake: " + err.Error()}
	}
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return Result{Detail: "tls: server sent no certificate"}
	}
	leaf := certs[0]
	now := r.clock().Now()
	days := math.Floor(leaf.NotAfter.Sub(now).Hours() / 24)
	res := Result{Value: days, HasValue: true}

	opts := x509.VerifyOptions{
		Roots:         r.RootCAs, // nil means the system roots
		Intermediates: x509.NewCertPool(),
		DNSName:       host, // also matches IP SANs when host is an IP literal
		CurrentTime:   now,
	}
	for _, c := range certs[1:] {
		opts.Intermediates.AddCert(c)
	}
	if _, err := leaf.Verify(opts); err != nil {
		res.Detail = "tls: " + err.Error()
		return res
	}
	if days < float64(spec.GetMinDays()) {
		res.Detail = fmt.Sprintf("tls: certificate expires soon (min %d days)", spec.GetMinDays())
		return res
	}
	res.OK = true
	return res
}
