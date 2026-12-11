package prober

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// fakeRDAP is an HTTPS server that answers /domain/<name> from a table of
// handlers and counts requests.
type fakeRDAP struct {
	mu       sync.Mutex
	requests map[string]int
	replies  map[string]func(w http.ResponseWriter, r *http.Request)
	srv      *httptest.Server
}

func newFakeRDAP(t *testing.T) *fakeRDAP {
	t.Helper()
	f := &fakeRDAP{requests: map[string]int{}, replies: map[string]func(http.ResponseWriter, *http.Request){}}
	f.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/domain/")
		f.mu.Lock()
		f.requests[name]++
		reply := f.replies[name]
		f.mu.Unlock()
		if r.Header.Get("Accept") != "application/rdap+json" {
			http.Error(w, "missing Accept header", http.StatusNotAcceptable)
			return
		}
		if reply == nil {
			http.NotFound(w, r)
			return
		}
		reply(w, r)
	}))
	f.srv.Config.ErrorLog = log.New(io.Discard, "", 0) // refused TLS handshakes are expected
	f.srv.StartTLS()
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRDAP) expires(name string, at time.Time) {
	f.set(name, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/rdap+json")
		fmt.Fprintf(w, `{"objectClassName":"domain","ldhName":%q,"events":[
			{"eventAction":"registration","eventDate":"2015-08-14T04:00:00Z"},
			{"eventAction":"expiration","eventDate":%q},
			{"eventAction":"last changed","eventDate":"2026-08-14T07:01:44Z"}]}`, name, at.Format(time.RFC3339))
	})
}

func (f *fakeRDAP) set(name string, reply func(w http.ResponseWriter, r *http.Request)) {
	f.mu.Lock()
	f.replies[name] = reply
	f.mu.Unlock()
}

func (f *fakeRDAP) status(name string, code int) {
	f.set(name, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) })
}

func (f *fakeRDAP) body(name, body string) {
	f.set(name, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(body)) })
}

func (f *fakeRDAP) redirect(name, to string) {
	f.set(name, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, http.StatusFound) })
}

func (f *fakeRDAP) count(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[name]
}

// addrPort is the listening address of a test server.
func addrPort(t *testing.T, srv *httptest.Server) netip.AddrPort {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ap, err := netip.ParseAddrPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	return ap
}

// trustOnly makes p's RDAP client trust the test certificate and connect to
// the listed servers only; every other address counts as not public.
func trustOnly(t *testing.T, p *Prober, srvs ...*httptest.Server) {
	t.Helper()
	roots := x509.NewCertPool()
	ok := map[netip.AddrPort]bool{}
	for _, s := range srvs {
		if c := s.Certificate(); c != nil {
			roots.AddCert(c)
		}
		ok[addrPort(t, s)] = true
	}
	p.rdapRoots = roots
	p.rdapAddrOK = func(ap netip.AddrPort) bool { return ok[ap] }
}

func newDomainEnv(t *testing.T) (*env, *fakeRDAP) {
	t.Helper()
	e := newEnv(t, "none") // the allowlist does not apply to domain probes
	rdap := newFakeRDAP(t)
	o := e.p.o
	o.RDAPBase = rdap.srv.URL + "/domain/"
	e.p = New(o)
	trustOnly(t, e.p, rdap.srv)
	return e, rdap
}

func TestDomainProbe(t *testing.T) {
	day := 24 * time.Hour
	tests := []struct {
		name      string
		setup     func(f *fakeRDAP, now time.Time)
		minDays   int
		ok        bool
		detail    string
		wantValue *float64
	}{
		{"enough days left", func(f *fakeRDAP, now time.Time) { f.expires("example.com", now.Add(90*day+time.Hour)) },
			30, true, "domain expires in 90 days (2027-05-30)", f64(90)},
		{"exactly the minimum", func(f *fakeRDAP, now time.Time) { f.expires("example.com", now.Add(30*day)) },
			30, true, "domain expires in 30 days (2027-03-31)", f64(30)},
		{"below the minimum", func(f *fakeRDAP, now time.Time) { f.expires("example.com", now.Add(10*day+12*time.Hour)) },
			30, false, "domain expires in 10 days (2027-03-11), below the minimum of 30", f64(10)},
		{"expired", func(f *fakeRDAP, now time.Time) { f.expires("example.com", now.Add(-10*day)) },
			0, false, "domain expired on 2027-02-19", f64(-10)},
		{"unknown domain", func(f *fakeRDAP, now time.Time) {},
			30, false, "domain: not found in RDAP (the registry may not offer RDAP)", nil},
		{"rate limited", func(f *fakeRDAP, now time.Time) { f.status("example.com", http.StatusTooManyRequests) },
			30, false, "domain: RDAP rate limit reached", nil},
		{"server error", func(f *fakeRDAP, now time.Time) { f.status("example.com", http.StatusBadGateway) },
			30, false, "domain: RDAP returned status 502", nil},
		{"no expiration event", func(f *fakeRDAP, now time.Time) {
			f.body("example.com", `{"events":[{"eventAction":"registration","eventDate":"2015-08-14T04:00:00Z"}]}`)
		}, 30, false, "domain: RDAP response has no expiration event", nil},
		{"not JSON", func(f *fakeRDAP, now time.Time) { f.body("example.com", `<html>`) },
			30, false, "domain: RDAP response is not valid JSON", nil},
		// The date the server sent is never echoed.
		{"bad date", func(f *fakeRDAP, now time.Time) {
			f.body("example.com", `{"events":[{"eventAction":"expiration","eventDate":"‮evil <b>x</b>"}]}`)
		}, 30, false, "domain: RDAP expiration date is not RFC 3339", nil},
		{"body over 1 MiB", func(f *fakeRDAP, now time.Time) {
			f.body("example.com", `{"padding":"`+strings.Repeat("x", maxRDAPBody)+`"}`)
		}, 30, false, "domain: RDAP response is larger than 1 MiB", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, rdap := newDomainEnv(t)
			tt.setup(rdap, e.clk.Now())
			id := e.add(store.Probe{Name: "domain", Kind: "domain", Target: "Example.COM", IntervalSec: 43200,
				Enabled: true, Params: store.ProbeParams{MinDays: tt.minDays}})
			e.p.Tick(context.Background())

			got := e.probe(id)
			if got.LastOK == nil || *got.LastOK != tt.ok || e.lastDetail(id) != tt.detail {
				t.Fatalf("ok = %v, detail = %q; want %v, %q", got.LastOK, e.lastDetail(id), tt.ok, tt.detail)
			}
			switch {
			case tt.wantValue == nil && got.LastValue != nil:
				t.Errorf("value = %v, want none", *got.LastValue)
			case tt.wantValue != nil && (got.LastValue == nil || *got.LastValue != *tt.wantValue):
				t.Errorf("value = %v, want %v", got.LastValue, *tt.wantValue)
			}
			if n := rdap.count("example.com"); n != 1 {
				t.Errorf("RDAP requests for the lower-cased name = %d, want 1", n)
			}
		})
	}
}

func f64(v float64) *float64 { return &v }

func TestDomainProbeSchedule(t *testing.T) {
	e, rdap := newDomainEnv(t)
	ctx := context.Background()
	rdap.expires("example.com", e.clk.Now().Add(90*24*time.Hour))
	// interval_sec is ignored for domain probes: the hub always waits 12 h.
	e.add(store.Probe{Name: "domain", Kind: "domain", Target: "example.com", IntervalSec: 60, Enabled: true})

	e.p.Tick(ctx)
	e.clk.Advance(11*time.Hour + 59*time.Minute)
	e.p.Tick(ctx)
	if n := rdap.count("example.com"); n != 1 {
		t.Fatalf("requests within 12 h = %d, want 1", n)
	}
	e.clk.Advance(time.Minute)
	e.p.Tick(ctx)
	if n := rdap.count("example.com"); n != 2 {
		t.Fatalf("requests after 12 h = %d, want 2", n)
	}

	// After a failed lookup the hub retries in 15 minutes.
	rdap.status("example.com", http.StatusBadGateway)
	e.clk.Advance(12 * time.Hour)
	e.p.Tick(ctx)
	e.clk.Advance(14 * time.Minute)
	e.p.Tick(ctx)
	if n := rdap.count("example.com"); n != 3 {
		t.Fatalf("requests 14 min after a failure = %d, want 3", n)
	}
	e.clk.Advance(time.Minute)
	e.p.Tick(ctx)
	if n := rdap.count("example.com"); n != 4 {
		t.Fatalf("requests 15 min after a failure = %d, want 4", n)
	}
}

func TestOneDomainLookupPerTick(t *testing.T) {
	e, rdap := newDomainEnv(t)
	ctx := context.Background()
	exp := e.clk.Now().Add(90 * 24 * time.Hour)
	rdap.expires("a.example", exp)
	rdap.expires("b.example", exp)
	e.add(store.Probe{Name: "a", Kind: "domain", Target: "a.example", Enabled: true})
	e.add(store.Probe{Name: "b", Kind: "domain", Target: "b.example", Enabled: true})

	e.p.Tick(ctx)
	if a, b := rdap.count("a.example"), rdap.count("b.example"); a+b != 1 {
		t.Fatalf("lookups in the first tick: a=%d b=%d, want one in total", a, b)
	}
	e.clk.Advance(5 * time.Second)
	e.p.Tick(ctx)
	if a, b := rdap.count("a.example"), rdap.count("b.example"); a != 1 || b != 1 {
		t.Fatalf("lookups after the second tick: a=%d b=%d, want 1 and 1", a, b)
	}
}

// domainOnce runs one domain probe for example.com and returns its detail.
func domainOnce(t *testing.T, e *env, timeoutSec int) string {
	t.Helper()
	id := e.add(store.Probe{Name: "domain", Kind: "domain", Target: "example.com", TimeoutSec: timeoutSec, Enabled: true})
	e.p.Tick(context.Background())
	if ok := e.probe(id).LastOK; ok == nil || *ok {
		t.Fatalf("last_ok = %v, want false", ok)
	}
	return e.lastDetail(id)
}

func TestDomainFollowsHTTPSRedirects(t *testing.T) {
	e, rdap := newDomainEnv(t)
	registry := newFakeRDAP(t)
	trustOnly(t, e.p, rdap.srv, registry.srv)
	registry.expires("example.com", e.clk.Now().Add(90*24*time.Hour))
	rdap.redirect("example.com", registry.srv.URL+"/domain/example.com")

	id := e.add(store.Probe{Name: "domain", Kind: "domain", Target: "example.com", Enabled: true})
	e.p.Tick(context.Background())
	if ok := e.probe(id).LastOK; ok == nil || !*ok || e.lastDetail(id) != "domain expires in 90 days (2027-05-30)" {
		t.Fatalf("ok = %v, detail = %q", ok, e.lastDetail(id))
	}
	if n := registry.count("example.com"); n != 1 {
		t.Fatalf("registry requests = %d, want 1", n)
	}
}

// The RDAP client talks HTTPS only, to public addresses only, and reports
// fixed texts: nothing a server sends ends up in the result.
func TestDomainRDAPClientIsHardened(t *testing.T) {
	t.Run("plain HTTP base URL", func(t *testing.T) {
		e, _ := newDomainEnv(t)
		plain := newPlainCounter(t)
		o := e.p.o
		o.RDAPBase = plain.srv.URL + "/domain/"
		e.p = New(o)
		trustOnly(t, e.p, plain.srv)
		if d := domainOnce(t, e, 0); d != "domain: RDAP URL is not HTTPS" {
			t.Errorf("detail = %q", d)
		}
		if plain.n() != 0 {
			t.Errorf("the plain HTTP server got %d requests", plain.n())
		}
	})
	t.Run("redirect to plain HTTP", func(t *testing.T) {
		e, rdap := newDomainEnv(t)
		plain := newPlainCounter(t)
		trustOnly(t, e.p, rdap.srv, plain.srv)
		rdap.redirect("example.com", plain.srv.URL+"/domain/example.com")
		if d := domainOnce(t, e, 0); d != "domain: RDAP redirected to a non-HTTPS URL" {
			t.Errorf("detail = %q", d)
		}
		if plain.n() != 0 {
			t.Errorf("the plain HTTP server got %d requests", plain.n())
		}
	})
	t.Run("redirect to an address that is not public", func(t *testing.T) {
		e, rdap := newDomainEnv(t)
		other := newFakeRDAP(t)
		other.expires("example.com", e.clk.Now().Add(90*24*time.Hour))
		rdap.redirect("example.com", other.srv.URL+"/domain/example.com")
		if d := domainOnce(t, e, 0); d != "domain: RDAP server address is not public" {
			t.Errorf("detail = %q", d)
		}
		if n := other.count("example.com"); n != 0 {
			t.Errorf("the refused server got %d requests", n)
		}
	})
	t.Run("redirect to a name that resolves to a refused address", func(t *testing.T) {
		e, rdap := newDomainEnv(t)
		other := newFakeRDAP(t)
		rdap.redirect("example.com", "https://localhost:"+fmt.Sprint(addrPort(t, other.srv).Port())+"/domain/example.com")
		if d := domainOnce(t, e, 0); d != "domain: RDAP server address is not public" {
			t.Errorf("detail = %q", d)
		}
		if n := other.count("example.com"); n != 0 {
			t.Errorf("the refused server got %d requests", n)
		}
	})
	t.Run("redirect loop", func(t *testing.T) {
		e, rdap := newDomainEnv(t)
		rdap.redirect("example.com", rdap.srv.URL+"/domain/example.com")
		if d := domainOnce(t, e, 0); d != "domain: RDAP redirected too many times" {
			t.Errorf("detail = %q", d)
		}
		if n := rdap.count("example.com"); n != maxRDAPRedirects+1 {
			t.Errorf("requests = %d, want %d", n, maxRDAPRedirects+1)
		}
	})
	t.Run("loopback without the test override", func(t *testing.T) {
		e, rdap := newDomainEnv(t)
		e.p.rdapAddrOK = nil // the production check
		rdap.expires("example.com", e.clk.Now().Add(90*24*time.Hour))
		if d := domainOnce(t, e, 0); d != "domain: RDAP server address is not public" {
			t.Errorf("detail = %q", d)
		}
		if n := rdap.count("example.com"); n != 0 {
			t.Errorf("requests = %d, want 0", n)
		}
	})
	t.Run("untrusted certificate", func(t *testing.T) {
		e, rdap := newDomainEnv(t)
		e.p.rdapRoots = x509.NewCertPool() // trusts nothing
		rdap.expires("example.com", e.clk.Now().Add(90*24*time.Hour))
		if d := domainOnce(t, e, 0); d != "domain: TLS connection to the RDAP server failed" {
			t.Errorf("detail = %q", d)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		e, rdap := newDomainEnv(t)
		rdap.set("example.com", func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		start := time.Now()
		if d := domainOnce(t, e, 1); d != "domain: RDAP lookup timed out" {
			t.Errorf("detail = %q", d)
		}
		if took := time.Since(start); took >= 5*time.Second {
			t.Errorf("the lookup took %v", took)
		}
	})
}

// plainCounter is a plain HTTP server that counts requests.
type plainCounter struct {
	mu    sync.Mutex
	count int
	srv   *httptest.Server
}

func newPlainCounter(t *testing.T) *plainCounter {
	t.Helper()
	c := &plainCounter{}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.count++
		c.mu.Unlock()
		w.Write([]byte(`{"events":[{"eventAction":"expiration","eventDate":"2030-01-01T00:00:00Z"}]}`))
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *plainCounter) n() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.count
}

func TestPublicRDAPAddr(t *testing.T) {
	for addr, want := range map[string]bool{
		"93.184.215.14":          true,
		"2606:2800:21f:cb07::":   true,
		"::ffff:93.184.215.14":   true,
		"127.0.0.1":              false,
		"::1":                    false,
		"0.0.0.0":                false,
		"::":                     false,
		"0.1.2.3":                false,
		"10.1.2.3":               false,
		"172.16.0.1":             false,
		"192.168.1.1":            false,
		"100.64.0.1":             false,
		"169.254.169.254":        false,
		"::ffff:169.254.169.254": false,
		"fd00:ec2::254":          false,
		"fc00::1":                false,
		"fe80::1":                false,
		"224.0.0.1":              false,
		"ff02::1":                false,
		"255.255.255.255":        false,
		"64:ff9b::a9fe:a9fe":     false, // NAT64 of 169.254.169.254
		"64:ff9b::5db8:d70e":     true,  // NAT64 of 93.184.215.14
		"2002:5db8:d70e::1":      true,  // 6to4 of 93.184.215.14
		"2002:a9fe:a9fe::1":      false, // 6to4 of 169.254.169.254
		"2002:7f00:1::1":         false, // 6to4 of 127.0.0.1
		"2002:c0a8:101::1":       false, // 6to4 of 192.168.1.1
		"fec0::1":                false, // site-local
		"64:ff9b:1::a01:203":     false, // local-use NAT64
		"240.0.0.1":              false,
		"250.1.2.3":              false,
		"198.18.0.1":             false,
		"198.19.255.255":         false,
		"192.0.0.1":              false,
		"192.0.1.1":              true,
	} {
		if got := publicRDAPAddr(netip.MustParseAddr(addr)); got != want {
			t.Errorf("publicRDAPAddr(%s) = %v, want %v", addr, got, want)
		}
	}
}
