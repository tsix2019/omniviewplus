package probe

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// startTLS serves a self-signed certificate valid for 127.0.0.1 and
// "localhost" between notBefore and notAfter. It returns the listener port,
// a pool that trusts the certificate and a counter of accepted connections.
// onHello, if given, sees every ClientHello.
func startTLS(t *testing.T, notBefore, notAfter time.Time, onHello ...func(*tls.ClientHelloInfo)) (port string, roots *x509.CertPool, accepted *atomic.Int64) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "probe-test"},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots = x509.NewCertPool()
	roots.AddCert(cert)

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
			for _, f := range onHello {
				f(h)
			}
			return nil, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	accepted = new(atomic.Int64)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			go func() {
				defer c.Close()
				_ = c.(*tls.Conn).Handshake()
				_, _ = io.Copy(io.Discard, c)
			}()
		}
	}()
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	return port, roots, accepted
}

func tlsSpec(target string, minDays uint32) *ovpv1.ProbeSpec {
	return &ovpv1.ProbeSpec{Id: 1, Kind: "tls", Target: target, IntervalSec: 60, TimeoutSec: 5, MinDays: minDays}
}

func TestTLSProbe(t *testing.T) {
	r := newTestRunner(loopbackOnly)
	fake := r.Clock.(*clock.Fake)
	now := fake.Now()
	// Expires 10 days and 1 hour after the fake "now": 10 whole days are left.
	port, roots, _ := startTLS(t, now.Add(-time.Hour), now.Add(10*24*time.Hour+time.Hour))
	r.RootCAs = roots
	r.Resolver = staticResolver{"127.0.0.1"}
	ctx := context.Background()

	res := r.Run(ctx, tlsSpec("127.0.0.1:"+port, 7))
	if !res.OK || !res.HasValue || res.Value != 10 {
		t.Fatalf("valid certificate: %+v, want OK with value 10", res)
	}

	res = r.Run(ctx, tlsSpec("localhost:"+port, 0))
	if !res.OK || res.Value != 10 {
		t.Fatalf("host name target: %+v, want OK with value 10", res)
	}

	res = r.Run(ctx, tlsSpec("127.0.0.1:"+port, 30))
	if res.OK || !res.HasValue || res.Value != 10 || res.Detail != "tls: certificate expires soon (min 30 days)" {
		t.Fatalf("min_days 30: %+v, want failure with value 10", res)
	}

	res = r.Run(ctx, tlsSpec("other.test:"+port, 0))
	if res.OK || !res.HasValue || !strings.HasPrefix(res.Detail, "tls: ") {
		t.Fatalf("wrong host name: %+v, want a verification failure that still carries the value", res)
	}

	untrusted := newTestRunner(loopbackOnly)
	untrusted.RootCAs = x509.NewCertPool()
	res = untrusted.Run(ctx, tlsSpec("127.0.0.1:"+port, 0))
	if res.OK || !res.HasValue || res.Value != 10 || !strings.HasPrefix(res.Detail, "tls: ") {
		t.Fatalf("untrusted chain: %+v, want failure with value 10", res)
	}

	blocked := newTestRunner(denyEverything)
	blocked.RootCAs = roots
	res = blocked.Run(ctx, tlsSpec("127.0.0.1:"+port, 0))
	if res.OK || res.HasValue || res.Detail != "blocked by agent allowlist" {
		t.Fatalf("blocked: %+v", res)
	}

	res = r.Run(ctx, tlsSpec("127.0.0.1", 0))
	if res.OK || res.Detail != "tls: target must be host:port" {
		t.Fatalf("target without port: %+v", res)
	}

	// The certificate expires while the probe keeps running: verification uses
	// the injected clock, and the value goes negative.
	fake.Advance(11 * 24 * time.Hour)
	res = r.Run(ctx, tlsSpec("127.0.0.1:"+port, 0))
	if res.OK || !res.HasValue || res.Value != -1 || !strings.Contains(res.Detail, "expired") {
		t.Fatalf("expired certificate: %+v, want failure with value -1", res)
	}
}

// The connection goes through the guard: a name is resolved, only allowed
// addresses are dialled, in turn, and a name whose every address is refused
// is never connected to.
func TestTLSProbeDialsThroughTheGuard(t *testing.T) {
	r := newTestRunner(loopbackOnly)
	now := r.Clock.Now()
	port, roots, accepted := startTLS(t, now.Add(-time.Hour), now.Add(100*24*time.Hour))
	r.RootCAs = roots
	ctx := context.Background()

	// Nothing listens on [::1]:port (or IPv6 is off): the first dial fails
	// and the next allowed address is used; 203.0.113.7 is never dialled.
	r.Resolver = staticResolver{"::1", "203.0.113.7", "127.0.0.1"}
	if res := r.Run(ctx, tlsSpec("localhost:"+port, 0)); !res.OK || res.Value != 100 {
		t.Fatalf("fallback: %+v, want OK with value 100", res)
	}

	before := accepted.Load()
	blocked := newTestRunner(loopbackOnly)
	blocked.RootCAs = roots
	blocked.Resolver = staticResolver{"203.0.113.7"}
	if res := blocked.Run(ctx, tlsSpec("localhost:"+port, 0)); res.OK || res.HasValue || res.Detail != "blocked by agent allowlist" {
		t.Fatalf("name resolving to a blocked address: %+v, want blocked", res)
	}
	if accepted.Load() != before {
		t.Error("a blocked target was connected to")
	}

	hub := newTestRunner(denyEverything)
	hub.BlockedDetail = "blocked by hub allowlist"
	if res := hub.Run(ctx, tlsSpec("127.0.0.1:"+port, 0)); res.Detail != "blocked by hub allowlist" {
		t.Fatalf("hub runner: %+v, want the hub's blocked detail", res)
	}
}

// The server name sent in the ClientHello is the target's host name, not
// the address dialled; an IP literal target sends none (RFC 6066 3).
func TestTLSProbeSendsTheHostNameAsSNI(t *testing.T) {
	r := newTestRunner(loopbackOnly)
	now := r.Clock.Now()
	sni := make(chan string, 4)
	port, roots, _ := startTLS(t, now.Add(-time.Hour), now.Add(100*24*time.Hour),
		func(h *tls.ClientHelloInfo) { sni <- h.ServerName })
	r.RootCAs = roots
	r.Resolver = staticResolver{"127.0.0.1"}
	ctx := context.Background()

	for _, tc := range []struct{ target, want string }{
		{"localhost:" + port, "localhost"},
		{"other.test:" + port, "other.test"},
		{"127.0.0.1:" + port, ""},
	} {
		r.Run(ctx, tlsSpec(tc.target, 0))
		select {
		case got := <-sni:
			if got != tc.want {
				t.Errorf("%s: SNI = %q, want %q", tc.target, got, tc.want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: no ClientHello arrived", tc.target)
		}
	}
}
