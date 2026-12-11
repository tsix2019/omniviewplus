package probe

import (
	"context"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func testRunner(procs ...string) *runner {
	return &runner{
		res:   net.DefaultResolver,
		dial:  (&net.Dialer{}).DialContext,
		procs: func(context.Context) ([]string, error) { return procs, nil },
		clk:   clock.Real(),
		goos:  "linux",
	}
}

func testServer(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello world") })
	mux.HandleFunc("/500", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", 500) })
	mux.HandleFunc("/out", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://203.0.113.9/", http.StatusFound)
	})
	// /hops/N redirects N times before answering 200.
	mux.HandleFunc("/hops/", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/hops/"))
		if n <= 0 {
			fmt.Fprint(w, "arrived")
			return
		}
		http.Redirect(w, r, "/hops/"+strconv.Itoa(n-1), http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func httpSpec(target string) *ovpv1.ProbeSpec {
	return &ovpv1.ProbeSpec{Id: 1, Kind: KindHTTP, Target: target, IntervalSec: 60, TimeoutSec: 5}
}

func TestRunHTTP(t *testing.T) {
	srv := testServer(t)
	r := testRunner()
	local := mustAllow(t, "local")
	ctx := context.Background()

	if res := r.run(ctx, httpSpec(srv.URL), local); !res.OK {
		t.Errorf("plain GET failed: %+v", res)
	}

	spec := httpSpec(srv.URL)
	spec.Expect = "world"
	if res := r.run(ctx, spec, local); !res.OK {
		t.Errorf("keyword present: %+v", res)
	}
	spec.Expect = "absent"
	if res := r.run(ctx, spec, local); res.OK || res.Detail != "keyword not found" {
		t.Errorf("keyword missing: %+v", res)
	}

	if res := r.run(ctx, httpSpec(srv.URL+"/500"), local); res.OK || !strings.Contains(res.Detail, "status 500") {
		t.Errorf("status 500 with default expectation: %+v", res)
	}
	spec = httpSpec(srv.URL + "/500")
	spec.ExpectStatus = 500
	if res := r.run(ctx, spec, local); !res.OK {
		t.Errorf("expect_status=500: %+v", res)
	}
	spec = httpSpec(srv.URL)
	spec.ExpectStatus = 204
	if res := r.run(ctx, spec, local); res.OK || !strings.Contains(res.Detail, "status 200, want 204") {
		t.Errorf("expect_status mismatch: %+v", res)
	}

	if res := r.run(ctx, httpSpec("ftp://example.com"), local); res.OK {
		t.Errorf("non-http target must fail: %+v", res)
	}
}

func TestRunHTTPRedirectLimit(t *testing.T) {
	srv := testServer(t)
	r := testRunner()
	local := mustAllow(t, "local")
	if res := r.run(context.Background(), httpSpec(srv.URL+"/hops/5"), local); !res.OK {
		t.Errorf("5 redirects must be followed: %+v", res)
	}
	if res := r.run(context.Background(), httpSpec(srv.URL+"/hops/6"), local); res.OK || !strings.Contains(res.Detail, "redirects") {
		t.Errorf("6 redirects must fail: %+v", res)
	}
}

func TestRunHTTPBlocked(t *testing.T) {
	srv := testServer(t)
	r := testRunner()
	// The server is local, but it redirects to a public address.
	res := r.run(context.Background(), httpSpec(srv.URL+"/out"), mustAllow(t, "local"))
	if res.OK || res.Detail != "blocked by agent allowlist" {
		t.Errorf("redirect to a public address: %+v", res)
	}
	res = r.run(context.Background(), httpSpec(srv.URL), mustAllow(t, "none"))
	if res.OK || res.Detail != "blocked by agent allowlist" {
		t.Errorf("allowlist none: %+v", res)
	}
}

func TestRunTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	r := testRunner()
	local := mustAllow(t, "local")
	tcp := func(target string) *ovpv1.ProbeSpec {
		return &ovpv1.ProbeSpec{Id: 2, Kind: KindTCP, Target: target, IntervalSec: 60, TimeoutSec: 2}
	}

	if res := r.run(context.Background(), tcp(ln.Addr().String()), local); !res.OK {
		t.Errorf("open port: %+v", res)
	}

	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := closed.Addr().String()
	closed.Close()
	if res := r.run(context.Background(), tcp(addr), local); res.OK || res.Detail == "blocked by agent allowlist" || res.Detail == "" {
		t.Errorf("closed port: %+v", res)
	}

	if res := r.run(context.Background(), tcp("8.8.8.8:53"), local); res.OK || res.Detail != "blocked by agent allowlist" {
		t.Errorf("public address under local: %+v", res)
	}
	if res := r.run(context.Background(), tcp("no-port"), local); res.OK || res.Detail != "target must be host:port" {
		t.Errorf("malformed target: %+v", res)
	}
}

func TestRunProcess(t *testing.T) {
	spec := func(name string) *ovpv1.ProbeSpec {
		return &ovpv1.ProbeSpec{Id: 3, Kind: KindProcess, Target: name, IntervalSec: 60, TimeoutSec: 5}
	}
	none := mustAllow(t, "none") // process probes ignore the allowlist
	r := testRunner("nginx", "sshd")
	if res := r.run(context.Background(), spec("nginx"), none); !res.OK {
		t.Errorf("running process: %+v", res)
	}
	if res := r.run(context.Background(), spec("ngin"), none); res.OK || res.Detail != "process not found" {
		t.Errorf("exact match required: %+v", res)
	}

	win := testRunner("Nginx.EXE")
	win.goos = "windows"
	if res := win.run(context.Background(), spec("nginx"), none); !res.OK {
		t.Errorf("Windows match should ignore case and .exe: %+v", res)
	}
}

func TestRunUnknownKindAndDetailLimit(t *testing.T) {
	r := testRunner()
	res := r.run(context.Background(), &ovpv1.ProbeSpec{Kind: "icmp", Target: strings.Repeat("x", 400)}, mustAllow(t, "any"))
	if res.OK || !strings.Contains(res.Detail, "unsupported probe kind") {
		t.Errorf("unknown kind: %+v", res)
	}
	res = r.run(context.Background(), &ovpv1.ProbeSpec{Kind: KindHTTP, Target: "http://" + strings.Repeat("a", 400) + ".invalid/"}, mustAllow(t, "any"))
	if res.OK || len(res.Detail) > 256 {
		t.Errorf("detail must be capped at 256 characters, got %d", len(res.Detail))
	}
}

func TestRunUsesPackageDefaults(t *testing.T) {
	// The exported entry point works end to end against a local listener.
	srv := testServer(t)
	if res := Run(context.Background(), httpSpec(srv.URL), mustAllow(t, "local")); !res.OK {
		t.Errorf("Run: %+v", res)
	}
}

// HTTPS probes trust the CA bundle the agent trusts for its hub (OVP_CA_FILE)
// in addition to the system roots.
func TestRunHTTPSUsesTheConfiguredRootCAs(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	t.Cleanup(srv.Close)
	local := mustAllow(t, "local")
	ctx := context.Background()

	if res := testRunner().run(ctx, httpSpec(srv.URL), local); res.OK || !strings.Contains(res.Detail, "certificate") {
		t.Errorf("without the private CA: %+v, want a certificate error", res)
	}

	if res := (&Runner{Allow: local}).Run(ctx, httpSpec(srv.URL)); res.OK || !strings.Contains(res.Detail, "certificate") {
		t.Errorf("Runner without RootCAs: %+v, want a certificate error", res)
	}
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	if res := (&Runner{Allow: local, RootCAs: pool}).Run(ctx, httpSpec(srv.URL)); !res.OK {
		t.Errorf("Runner with the private CA: %+v, want success", res)
	}
}
