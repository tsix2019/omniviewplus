package probe

import (
	"context"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type dnsAnswer func(b *dnsmessage.Builder, h dnsmessage.ResourceHeader) error

// startDNS runs a UDP DNS server on the loopback interface that answers every
// question with the records registered for its type (none means an empty
// NOERROR answer). It returns the server address and a counter of the
// queries it received.
func startDNS(t *testing.T, answers map[dnsmessage.Type][]dnsAnswer) (string, *atomic.Int64) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	var queries atomic.Int64
	go func() {
		buf := make([]byte, 1500)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			queries.Add(1)
			var p dnsmessage.Parser
			h, err := p.Start(buf[:n])
			if err != nil {
				continue
			}
			q, err := p.Question()
			if err != nil {
				continue
			}
			b := dnsmessage.NewBuilder(nil, dnsmessage.Header{
				ID: h.ID, Response: true, Authoritative: true, RecursionAvailable: true,
			})
			b.EnableCompression()
			_ = b.StartQuestions()
			_ = b.Question(q)
			_ = b.StartAnswers()
			rh := dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: 60}
			for _, add := range answers[q.Type] {
				_ = add(&b, rh)
			}
			out, err := b.Finish()
			if err != nil {
				continue
			}
			_, _ = pc.WriteTo(out, addr)
		}
	}()
	return pc.LocalAddr().String(), &queries
}

func testZone() map[dnsmessage.Type][]dnsAnswer {
	return map[dnsmessage.Type][]dnsAnswer{
		dnsmessage.TypeA: {func(b *dnsmessage.Builder, h dnsmessage.ResourceHeader) error {
			return b.AResource(h, dnsmessage.AResource{A: [4]byte{192, 0, 2, 10}})
		}},
		dnsmessage.TypeTXT: {func(b *dnsmessage.Builder, h dnsmessage.ResourceHeader) error {
			return b.TXTResource(h, dnsmessage.TXTResource{TXT: []string{"v=spf1 -all"}})
		}},
		dnsmessage.TypeMX: {func(b *dnsmessage.Builder, h dnsmessage.ResourceHeader) error {
			return b.MXResource(h, dnsmessage.MXResource{Pref: 10, MX: dnsmessage.MustNewName("mail.example.test.")})
		}},
		dnsmessage.TypeNS: {func(b *dnsmessage.Builder, h dnsmessage.ResourceHeader) error {
			return b.NSResource(h, dnsmessage.NSResource{NS: dnsmessage.MustNewName("ns1.example.test.")})
		}},
	}
}

func dnsSpec(server, typ, expect string) *ovpv1.ProbeSpec {
	return &ovpv1.ProbeSpec{Id: 1, Kind: "dns", Target: "example.test", IntervalSec: 60, TimeoutSec: 5,
		DnsType: typ, DnsServer: server, Expect: expect}
}

func TestDNSProbe(t *testing.T) {
	server, _ := startDNS(t, testZone())
	tests := []struct {
		name        string
		typ, expect string
		ok          bool
		detail      string
	}{
		{"default type is A", "", "", true, ""},
		{"A with matching expect", "A", "192.0.2.10", true, ""},
		{"A with other expect", "A", "10.0.0.1", false, `dns: "10.0.0.1" not in answer 192.0.2.10`},
		{"TXT", "TXT", "spf1", true, ""},
		{"MX", "MX", "10 mail.example.test", true, ""},
		{"NS", "NS", "ns1.example.test", true, ""},
		{"no AAAA record", "AAAA", "", false, "dns: "},
		{"unsupported type", "SRV", "", false, "dns: unsupported dns_type SRV"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := newTestRunner(loopbackOnly).Run(context.Background(), dnsSpec(server, tt.typ, tt.expect))
			if res.OK != tt.ok || !strings.Contains(res.Detail, tt.detail) {
				t.Fatalf("Run() = %+v, want ok = %v, detail containing %q", res, tt.ok, tt.detail)
			}
		})
	}
}

func TestDNSProbeServerIsCheckedAgainstAllowlist(t *testing.T) {
	server, queries := startDNS(t, testZone())
	res := newTestRunner(denyEverything).Run(context.Background(), dnsSpec(server, "A", ""))
	if res.OK || res.Detail != "blocked by agent allowlist" {
		t.Fatalf("Run() = %+v, want blocked", res)
	}
	if n := queries.Load(); n != 0 {
		t.Errorf("the blocked server received %d queries", n)
	}
}

// A dns_server given by name is resolved and every address is checked; the
// query goes only to an allowed address, never to the name.
func TestDNSProbeServerName(t *testing.T) {
	server, _ := startDNS(t, testZone())
	_, port, _ := net.SplitHostPort(server)

	r := newTestRunner(loopbackOnly)
	r.Resolver = staticResolver{"203.0.113.7", "127.0.0.1"}
	if res := r.Run(context.Background(), dnsSpec("ns.test:"+port, "A", "192.0.2.10")); !res.OK {
		t.Fatalf("server by name: %+v, want OK through the allowed address", res)
	}

	blocked := newTestRunner(loopbackOnly)
	blocked.Resolver = staticResolver{"203.0.113.7"}
	if res := blocked.Run(context.Background(), dnsSpec("ns.test:"+port, "A", "")); res.OK || res.Detail != "blocked by agent allowlist" {
		t.Fatalf("server resolving to a blocked address: %+v, want blocked", res)
	}

	hub := newTestRunner(denyEverything)
	hub.BlockedDetail = "blocked by hub allowlist"
	if res := hub.Run(context.Background(), dnsSpec(server, "A", "")); res.Detail != "blocked by hub allowlist" {
		t.Fatalf("hub runner: %+v, want the hub's blocked detail", res)
	}
}

// A failed lookup reports what went wrong, not the resolver address the Go
// resolver picked from the system configuration (it is never used).
func TestDNSProbeFailureDetail(t *testing.T) {
	server, _ := startDNS(t, testZone())
	res := newTestRunner(loopbackOnly).Run(context.Background(), dnsSpec(server, "AAAA", ""))
	if res.OK || res.Detail != "dns: no such host" {
		t.Fatalf("Run() = %+v, want dns: no such host", res)
	}
}

func TestDNSProbeEmptyTarget(t *testing.T) {
	spec := dnsSpec("", "A", "")
	spec.Target = " . "
	res := newTestRunner(loopbackOnly).Run(context.Background(), spec)
	if res.OK || res.Detail != "dns: empty target" {
		t.Fatalf("Run() = %+v", res)
	}
}

// A dns_server port outside 1-65535 is refused at run time too (agents
// also get specs from older hubs), and nothing is sent.
func TestDNSProbeRefusesABadServerPort(t *testing.T) {
	for _, server := range []string{"127.0.0.1:0", "127.0.0.1:65536", "127.0.0.1:x", ":53"} {
		res := newTestRunner(loopbackOnly).Run(context.Background(), dnsSpec(server, "A", ""))
		if res.OK || res.Detail != "dns: invalid dns_server" {
			t.Errorf("dns_server %q: Run() = %+v", server, res)
		}
	}
}
