package probe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"reflect"
	"testing"
)

// fakeResolver returns answers[i] on the i-th lookup (the last one repeats).
type fakeResolver struct {
	answers [][]string
	calls   int
}

func (f *fakeResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	i := f.calls
	if i >= len(f.answers) {
		i = len(f.answers) - 1
	}
	f.calls++
	var out []netip.Addr
	for _, s := range f.answers[i] {
		out = append(out, netip.MustParseAddr(s))
	}
	return out, nil
}

type dialRecorder struct{ addrs []string }

func (d *dialRecorder) dial(_ context.Context, _, addr string) (net.Conn, error) {
	d.addrs = append(d.addrs, addr)
	a, b := net.Pipe()
	b.Close()
	return a, nil
}

func newGuard(t *testing.T, spec string, answers ...[]string) (*guard, *dialRecorder) {
	rec := &dialRecorder{}
	return &guard{
		allow: mustAllow(t, spec),
		kind:  KindTCP,
		res:   &fakeResolver{answers: answers},
		dial:  rec.dial,
	}, rec
}

func TestGuardIPLiterals(t *testing.T) {
	g, rec := newGuard(t, "local")
	if _, err := g.DialContext(context.Background(), "tcp", "127.0.0.1:80"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.DialContext(context.Background(), "tcp", "[fd00::1]:80"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"127.0.0.1:80", "[fd00::1]:80"}; !reflect.DeepEqual(rec.addrs, want) {
		t.Errorf("dialed %v, want %v", rec.addrs, want)
	}

	g, rec = newGuard(t, "local")
	_, err := g.DialContext(context.Background(), "tcp", "8.8.8.8:53")
	if !errors.Is(err, errBlocked) || !g.blocked.Load() || len(rec.addrs) != 0 {
		t.Errorf("public literal: err=%v blocked=%v dialed=%v", err, g.blocked.Load(), rec.addrs)
	}
}

func TestGuardResolvesThenFilters(t *testing.T) {
	g, rec := newGuard(t, "local", []string{"8.8.8.8", "192.168.1.5"})
	if _, err := g.DialContext(context.Background(), "tcp", "mixed.example:443"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"192.168.1.5:443"}; !reflect.DeepEqual(rec.addrs, want) {
		t.Errorf("dialed %v, want only the allowed address %v", rec.addrs, want)
	}

	g, rec = newGuard(t, "local", []string{"8.8.8.8"})
	_, err := g.DialContext(context.Background(), "tcp", "public.example:443")
	if !errors.Is(err, errBlocked) || len(rec.addrs) != 0 {
		t.Errorf("public host: err=%v dialed=%v", err, rec.addrs)
	}
}

// A hostile DNS server answers with a private address first and a public one
// afterwards. The guard must dial the address it checked, never the name.
func TestGuardDNSRebinding(t *testing.T) {
	g, rec := newGuard(t, "local", []string{"192.168.1.5"}, []string{"8.8.8.8"})

	if _, err := g.DialContext(context.Background(), "tcp", "rebind.example:80"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"192.168.1.5:80"}; !reflect.DeepEqual(rec.addrs, want) {
		t.Fatalf("dialed %v, want the checked IP literal %v", rec.addrs, want)
	}

	_, err := g.DialContext(context.Background(), "tcp", "rebind.example:80")
	if !errors.Is(err, errBlocked) {
		t.Errorf("second dial: err = %v, want blocked", err)
	}
	for _, a := range rec.addrs {
		if host, _, _ := net.SplitHostPort(a); net.ParseIP(host) == nil {
			t.Errorf("the dialer was handed a hostname (%q); it could be re-resolved", a)
		}
	}
	if len(rec.addrs) != 1 {
		t.Errorf("dialed %v, want exactly one connection", rec.addrs)
	}
}

func TestGuardHostnameAllowedByName(t *testing.T) {
	g, rec := newGuard(t, "example.com", []string{"8.8.8.8"})
	if _, err := g.DialContext(context.Background(), "tcp", "example.com:443"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"8.8.8.8:443"}; !reflect.DeepEqual(rec.addrs, want) {
		t.Errorf("dialed %v, want %v", rec.addrs, want)
	}
}

func TestGuardEmptyResolutionIsNotBlocked(t *testing.T) {
	g, _ := newGuard(t, "local", []string{})
	_, err := g.DialContext(context.Background(), "tcp", "nothing.example:80")
	if err == nil || errors.Is(err, errBlocked) || g.blocked.Load() {
		t.Errorf("err = %v, blocked = %v; want a plain resolution error", err, g.blocked.Load())
	}
}

func TestGuardBlocksMetadataUnderLocal(t *testing.T) {
	g, rec := newGuard(t, "local", []string{"169.254.169.254"})
	_, err := g.DialContext(context.Background(), "tcp", "metadata.example:80")
	if !errors.Is(err, errBlocked) || !g.blocked.Load() || len(rec.addrs) != 0 {
		t.Errorf("err=%v blocked=%v dialed=%v", err, g.blocked.Load(), rec.addrs)
	}
}
