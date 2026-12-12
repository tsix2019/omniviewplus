package sso

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

func TestHTTPClient_DoesNotFollowRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			t.Error("the redirect was followed")
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer srv.Close()
	resp, err := newHTTPClient().Get(srv.URL + "/.well-known/openid-configuration")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want the 302 itself", resp.StatusCode)
	}
}

func TestHTTPClient_CapsBodies(t *testing.T) {
	for _, c := range []struct {
		size int
		ok   bool
	}{{maxIdPBody, true}, {maxIdPBody + 1, false}, {4 * maxIdPBody, false}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, strings.Repeat("x", c.size))
		}))
		resp, err := newHTTPClient().Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		srv.Close()
		if c.ok && (err != nil || len(b) != c.size) {
			t.Fatalf("%d bytes: read %d, %v", c.size, len(b), err)
		}
		if !c.ok && !errors.Is(err, errBodyTooLarge) {
			t.Fatalf("%d bytes: err = %v, want errBodyTooLarge", c.size, err)
		}
	}
}

func TestHTTPClient_RefusesCloudMetadata(t *testing.T) {
	for _, u := range []string{"http://169.254.169.254/latest/meta-data/", "http://[fd00:ec2::254]/", "http://169.254.170.2/v2/credentials"} {
		if _, err := newHTTPClient().Get(u); !errors.Is(err, errMetadataAddress) {
			t.Errorf("%s: err = %v, want errMetadataAddress", u, err)
		}
	}
	// The dialer checks the address it is about to connect to, so a name
	// that resolves into the ranges is refused as well.
	tr := newHTTPClient().Transport.(cappedTransport).next.(*http.Transport)
	for _, addr := range []string{"169.254.169.254:80", "[fd00:ec2::254]:443", "[::ffff:169.254.169.254]:80"} {
		conn, err := tr.DialContext(context.Background(), "tcp", addr)
		if conn != nil {
			conn.Close()
		}
		if !errors.Is(err, errMetadataAddress) {
			t.Errorf("dial %s: err = %v, want errMetadataAddress", addr, err)
		}
	}
	if err := refuseMetadataDial("tcp", "127.0.0.1:443", nil); err != nil {
		t.Fatalf("loopback refused: %v", err)
	}
}

// With no HTTPClient in Options the hub uses newHTTPClient: a full sign-in
// works through it, and a discovery document behind a redirect or larger
// than maxIdPBody is refused.
func TestOIDC_DefaultClient(t *testing.T) {
	ctx := context.Background()
	var idp *testIDP
	e, svc := newFixture(t, hubtest.Origin, func(o *Options) { idp = newTestIDP(t, o.Clock) })
	if err := svc.Save(ctx, Settings{Enabled: true, Issuer: idp.Issuer(), ClientID: idp.clientID,
		ClientSecret: idp.clientSecret, AutoCreate: true}); err != nil {
		t.Fatal(err)
	}
	f := &flowFixture{e: e, svc: svc, idp: idp}
	if rec := f.login(t); sessionCookie(rec.Header()) == nil {
		t.Fatalf("sign-in through the default client failed: %s", rec.Header().Get("Location"))
	}

	// Each server would serve a valid discovery document for its own URL if
	// the client followed the redirect or read the whole body.
	for _, name := range []string{"redirect", "oversized"} {
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			doc := `{"issuer":"` + srv.URL + `","authorization_endpoint":"` + srv.URL + `/authorize",` +
				`"token_endpoint":"` + srv.URL + `/token","jwks_uri":"` + srv.URL + `/jwks"`
			switch {
			case name == "redirect" && r.URL.Path == "/.well-known/openid-configuration":
				http.Redirect(w, r, "/real", http.StatusFound)
				return
			case name == "oversized":
				doc += `,"padding":"` + strings.Repeat("x", maxIdPBody) + `"`
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, doc+"}")
		}))
		if err := svc.Save(ctx, Settings{Enabled: true, Issuer: srv.URL, ClientID: "ovp", ClientSecret: "s"}); err != nil {
			t.Fatal(err)
		}
		resp := e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/start", nil)
		if loc := resp.Header.Get("Location"); !strings.Contains(loc, "oidc_error=provider_error") {
			t.Errorf("%s: start = %d, Location %q, want provider_error", name, resp.Status, loc)
		}
		srv.Close()
	}
}

// Concurrent sign-ins share one discovery fetch, without holding provMu
// during it (run with -race in CI and Docker).
func TestProvider_SharedDiscovery(t *testing.T) {
	f := newFlowFixture(t, nil)
	block := make(chan struct{})
	var started sync.WaitGroup
	started.Add(1)
	inner := f.svc.opt.HTTPClient.Transport
	if inner == nil {
		inner = http.DefaultTransport
	}
	var once sync.Once
	f.svc.opt.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		once.Do(func() { started.Done(); <-block }) // hold the first discovery until every caller waits
		return inner.RoundTrip(r)
	})}
	const n = 8
	errs := make(chan error, n)
	go func() {
		_, err := f.svc.provider(context.Background(), f.idp.Issuer())
		errs <- err
	}()
	started.Wait()
	for range n - 1 {
		go func() {
			_, err := f.svc.provider(context.Background(), f.idp.Issuer())
			errs <- err
		}()
	}
	// Callers that arrive while the fetch is held wait for it; any that
	// arrive later find the cached provider. Either way: one fetch.
	close(block)
	for range n {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if c := f.idp.DiscoveryCalls(); c != 1 {
		t.Fatalf("discovery calls = %d, want 1", c)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

// The http exception for loopback endpoints holds only for a loopback
// issuer: a remote https issuer cannot send the code and the client secret,
// or fetch its keys, over plain http on the hub's own host.
func TestCheckEndpoints(t *testing.T) {
	cases := []struct {
		issuer, endpoint string
		ok               bool
	}{
		{"https://idp.example.com", "https://idp.example.com/token", true},
		{"https://idp.example.com", "https://other.example.com/token", true},
		{"https://idp.example.com", "http://idp.example.com/token", false},
		{"https://idp.example.com", "http://127.0.0.1/token", false},
		{"https://idp.example.com", "http://localhost:8080/token", false},
		{"https://idp.example.com", "http://[::1]/token", false},
		{"http://127.0.0.1:5556", "http://127.0.0.1:5556/token", true},
		{"http://localhost:8080", "http://127.0.0.2/token", true},
		{"https://localhost", "http://localhost/token", true},
		{"http://127.0.0.1:5556", "http://idp.example.com/token", false},
		{"https://idp.example.com", "ftp://idp.example.com/token", false},
		{"https://idp.example.com", "/token", false},
	}
	for _, c := range cases {
		for _, field := range []string{"authorization_endpoint", "token_endpoint", "jwks_uri"} {
			ep := map[string]string{
				"authorization_endpoint": "https://idp.example.com/auth",
				"token_endpoint":         "https://idp.example.com/token",
				"jwks_uri":               "https://idp.example.com/jwks",
			}
			ep[field] = c.endpoint
			err := checkEndpoints(c.issuer, ep["authorization_endpoint"], ep["token_endpoint"], ep["jwks_uri"])
			if (err == nil) != c.ok {
				t.Errorf("issuer %s, %s %s: err = %v, want ok=%v", c.issuer, field, c.endpoint, err, c.ok)
			}
		}
	}
}
