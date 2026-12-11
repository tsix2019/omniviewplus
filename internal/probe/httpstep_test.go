package probe

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func newAPIServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"user":"u"}` || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "bad login", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"token":"abc","id":7}}`))
	})
	mux.HandleFunc("GET /items/7", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer abc" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","count":3}`))
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","count":3}`))
	})
	mux.HandleFunc("GET /teapot", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("GET /away", func(w http.ResponseWriter, r *http.Request) {
		// 10.255.255.1 is never dialled: the allowlist rejects it first.
		http.Redirect(w, r, "http://10.255.255.1/", http.StatusFound)
	})
	mux.HandleFunc("GET /loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func loginSteps(base string) []*ovpv1.HttpStep {
	return []*ovpv1.HttpStep{
		{
			Method:  "POST",
			Url:     base + "/login",
			Headers: map[string]string{"Content-Type": "application/json"},
			Body:    `{"user":"u"}`,
			Extract: map[string]string{"token": "data.token", "id": "data.id"},
		},
		{
			Url:        base + "/items/{{id}}",
			Headers:    map[string]string{"Authorization": "Bearer {{ token }}"},
			JsonPath:   "status",
			JsonExpect: "== ok",
		},
	}
}

func multistep(steps []*ovpv1.HttpStep) *ovpv1.ProbeSpec {
	return &ovpv1.ProbeSpec{Id: 1, Kind: "multistep", IntervalSec: 60, TimeoutSec: 5, Steps: steps}
}

// writeRunner is a test runner with the probe_write opt-in on, which the
// login flow (POST with a body) needs.
func writeRunner(allow Allowlist) *Runner {
	r := newTestRunner(allow)
	r.AllowWrite = true
	return r
}

func TestMultistepPassesVariablesBetweenSteps(t *testing.T) {
	srv := newAPIServer(t)
	res := writeRunner(loopbackOnly).Run(context.Background(), multistep(loginSteps(srv.URL)))
	if !res.OK {
		t.Fatalf("Run() = %+v, want OK", res)
	}
}

func TestMultistepFailures(t *testing.T) {
	srv := newAPIServer(t)
	failing := loginSteps(srv.URL)
	failing[1].JsonExpect = "== down"
	undefined := loginSteps(srv.URL)
	undefined[1].Url = srv.URL + "/items/{{nope}}"
	nine := make([]*ovpv1.HttpStep, 9)
	for i := range nine {
		nine[i] = &ovpv1.HttpStep{Url: srv.URL + "/health"}
	}
	tests := []struct {
		name   string
		steps  []*ovpv1.HttpStep
		detail string
	}{
		{"condition in second step", failing, "step 2: json condition failed: status == down (status 200, 25 bytes)"},
		{"undefined variable", undefined, "step 2: undefined variable {{nope}}"},
		{"unexpected status", []*ovpv1.HttpStep{{Url: srv.URL + "/teapot"}}, "step 1: status 418 (2 bytes)"},
		{"status mismatch", []*ovpv1.HttpStep{{Url: srv.URL + "/health", ExpectStatus: 204}}, "step 1: status 200, want 204 (25 bytes)"},
		{"keyword missing", []*ovpv1.HttpStep{{Url: srv.URL + "/health", Expect: "nope"}}, "step 1: keyword not found (status 200, 25 bytes)"},
		{"bad extract", []*ovpv1.HttpStep{{Url: srv.URL + "/health", Extract: map[string]string{"x": "missing"}}}, "step 1: extract x: json path missing not found"},
		{"bad method", []*ovpv1.HttpStep{{Method: "PATCH", Url: srv.URL + "/health"}}, "step 1: unsupported method PATCH"},
		{"bad url", []*ovpv1.HttpStep{{Url: "ftp://127.0.0.1/"}}, "step 1: invalid url"},
		{"redirect loop", []*ovpv1.HttpStep{{Url: srv.URL + "/loop"}}, "stopped after 5 redirects"},
		{"no steps", nil, "multistep: needs 1-8 steps"},
		{"too many steps", nine, "multistep: needs 1-8 steps"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := writeRunner(loopbackOnly).Run(context.Background(), multistep(tt.steps))
			if res.OK || !strings.Contains(res.Detail, tt.detail) {
				t.Fatalf("Run() = %+v, want failure containing %q", res, tt.detail)
			}
		})
	}
}

func TestMultistepBlockedByAllowlist(t *testing.T) {
	srv := newAPIServer(t)
	res := writeRunner(denyEverything).Run(context.Background(), multistep(loginSteps(srv.URL)))
	if res.OK || res.Detail != "blocked by agent allowlist" {
		t.Fatalf("Run() = %+v, want the agent allowlist message", res)
	}

	hub := writeRunner(denyEverything)
	hub.BlockedDetail = "blocked by hub allowlist"
	res = hub.Run(context.Background(), multistep(loginSteps(srv.URL)))
	if res.OK || res.Detail != "blocked by hub allowlist" {
		t.Fatalf("Run() = %+v, want the hub allowlist message", res)
	}
}

// A redirect must not be a way around the allowlist: the first hop is allowed,
// the redirect target is not.
func TestRedirectTargetIsCheckedAgainstAllowlist(t *testing.T) {
	srv := newAPIServer(t)
	res := newTestRunner(loopbackOnly).Run(context.Background(), multistep([]*ovpv1.HttpStep{{Url: srv.URL + "/away"}}))
	if res.OK || res.Detail != "blocked by agent allowlist" {
		t.Fatalf("Run() = %+v, want blocked", res)
	}
}

func TestHTTPJSONCondition(t *testing.T) {
	srv := newAPIServer(t)
	spec := func(path, expect string) *ovpv1.ProbeSpec {
		return &ovpv1.ProbeSpec{Id: 1, Kind: "http", Target: srv.URL + "/health", IntervalSec: 60, TimeoutSec: 5,
			JsonPath: path, JsonExpect: expect}
	}
	if res := newTestRunner(loopbackOnly).Run(context.Background(), spec("count", "> 2")); !res.OK {
		t.Fatalf("count > 2: %+v, want OK", res)
	}
	res := newTestRunner(loopbackOnly).Run(context.Background(), spec("count", "> 5"))
	if res.OK || res.Detail != "http: json condition failed: count > 5 (status 200, 25 bytes)" {
		t.Fatalf("count > 5: %+v, want a failed condition", res)
	}
	withKeyword := spec("status", "== ok")
	withKeyword.Expect = "nope"
	if res := newTestRunner(loopbackOnly).Run(context.Background(), withKeyword); res.OK || !strings.Contains(res.Detail, "keyword not found") {
		t.Fatalf("keyword: %+v, want keyword failure", res)
	}
	if res := newTestRunner(denyEverything).Run(context.Background(), spec("count", "> 2")); res.OK || res.Detail != "blocked by agent allowlist" {
		t.Fatalf("blocked: %+v", res)
	}
}

func TestSubstitute(t *testing.T) {
	vars := map[string]string{"a": "1", "b_2": "two"}
	got, err := substitute("x={{a}}&y={{ b_2 }}&z={{a}}", vars)
	if err != nil || got != "x=1&y=two&z=1" {
		t.Fatalf("substitute() = %q, %v", got, err)
	}
	if got, err := substitute("no variables {here}", vars); err != nil || got != "no variables {here}" {
		t.Fatalf("substitute() = %q, %v", got, err)
	}
	if _, err := substitute("{{missing}}", vars); err == nil || err.Error() != "undefined variable {{missing}}" {
		t.Fatalf("substitute() error = %v", err)
	}
}

// countingServer answers 200 with a JSON body to everything and counts the
// requests by method.
func countingServer(t *testing.T) (*httptest.Server, *atomic.Int64, *atomic.Int64) {
	t.Helper()
	var reads, writes atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			reads.Add(1)
		} else {
			writes.Add(1)
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &reads, &writes
}

// D7: without the agent's probe_write opt-in a multistep probe may only send
// GET and HEAD requests without a body. A probe with a refused step is
// refused as a whole, before its first request.
func TestMultistepRefusesWritesWithoutOptIn(t *testing.T) {
	srv, reads, writes := countingServer(t)
	tests := []struct {
		name   string
		steps  []*ovpv1.HttpStep
		detail string
	}{
		{"post", []*ovpv1.HttpStep{{Url: srv.URL + "/a"}, {Method: "POST", Url: srv.URL + "/b"}},
			"step 2: blocked by agent: method POST not allowed (probe_write is off)"},
		{"put", []*ovpv1.HttpStep{{Method: "put", Url: srv.URL + "/a"}},
			"step 1: blocked by agent: method PUT not allowed (probe_write is off)"},
		{"delete", []*ovpv1.HttpStep{{Method: "DELETE", Url: srv.URL + "/a"}},
			"step 1: blocked by agent: method DELETE not allowed (probe_write is off)"},
		{"get with a body", []*ovpv1.HttpStep{{Url: srv.URL + "/a", Body: "x"}},
			"step 1: blocked by agent: request body not allowed (probe_write is off)"},
		{"login flow", loginSteps(srv.URL),
			"step 1: blocked by agent: method POST not allowed (probe_write is off)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := newTestRunner(loopbackOnly).Run(context.Background(), multistep(tt.steps))
			if res.OK || res.Detail != tt.detail {
				t.Fatalf("Run() = %+v, want detail %q", res, tt.detail)
			}
		})
	}
	if n, m := reads.Load(), writes.Load(); n != 0 || m != 0 {
		t.Fatalf("server saw %d reads and %d writes, want none: refused probes must send nothing", n, m)
	}

	// GET and HEAD without a body need no opt-in.
	res := newTestRunner(loopbackOnly).Run(context.Background(), multistep([]*ovpv1.HttpStep{
		{Url: srv.URL + "/a", JsonPath: "status", JsonExpect: "== ok"},
		{Method: "HEAD", Url: srv.URL + "/b"},
	}))
	if !res.OK || reads.Load() != 2 || writes.Load() != 0 {
		t.Fatalf("read-only probe: %+v, reads %d, writes %d; want OK with 2 reads", res, reads.Load(), writes.Load())
	}
}

func TestMultistepWriteOptInAllowsWrites(t *testing.T) {
	srv, _, writes := countingServer(t)
	steps := []*ovpv1.HttpStep{
		{Method: "POST", Url: srv.URL + "/a", Body: `{"x":1}`},
		{Method: "PUT", Url: srv.URL + "/b", Body: "y"},
		{Method: "DELETE", Url: srv.URL + "/c"},
	}
	if res := writeRunner(loopbackOnly).Run(context.Background(), multistep(steps)); !res.OK {
		t.Fatalf("Run() = %+v, want OK with probe_write on", res)
	}
	if writes.Load() != 3 {
		t.Fatalf("server saw %d write requests, want 3", writes.Load())
	}
}

// D7: a failure detail reports the status, the size and the expectation that
// did not hold, never anything the probed service sent: no body text, no
// extracted value, no redirect target.
func TestFailureDetailsCarryNoResponseContent(t *testing.T) {
	const secret = "s3cr3t"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /doc", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"token":"` + secret + `","n":"` + secret + `"}`))
	})
	mux.HandleFunc("GET /err", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, secret, http.StatusInternalServerError)
	})
	mux.HandleFunc("GET /redirect", func(w http.ResponseWriter, r *http.Request) {
		// A closed loopback port: allowed, so the dial error is what comes back.
		http.Redirect(w, r, "http://127.0.0.1:1/"+secret, http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	tests := []struct {
		name  string
		steps []*ovpv1.HttpStep
	}{
		{"json condition", []*ovpv1.HttpStep{{Url: srv.URL + "/doc", JsonPath: "token", JsonExpect: "== other"}}},
		{"keyword", []*ovpv1.HttpStep{{Url: srv.URL + "/doc", Expect: "absent"}}},
		{"error status", []*ovpv1.HttpStep{{Url: srv.URL + "/err"}}},
		{"status mismatch", []*ovpv1.HttpStep{{Url: srv.URL + "/doc", ExpectStatus: 204}}},
		{"extracted value in a failing url", []*ovpv1.HttpStep{
			{Url: srv.URL + "/doc", Extract: map[string]string{"t": "token"}},
			{Url: "http://127.0.0.1:1/{{t}}"},
		}},
		{"redirect target", []*ovpv1.HttpStep{{Url: srv.URL + "/redirect"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := newTestRunner(loopbackOnly).Run(context.Background(), multistep(tt.steps))
			if res.OK || res.Detail == "" {
				t.Fatalf("Run() = %+v, want a failure", res)
			}
			if strings.Contains(res.Detail, secret) {
				t.Fatalf("detail %q quotes the response", res.Detail)
			}
		})
	}

	spec := &ovpv1.ProbeSpec{Id: 1, Kind: "http", Target: srv.URL + "/doc", IntervalSec: 60, TimeoutSec: 5,
		JsonPath: "n", JsonExpect: "contains zzz"}
	if res := newTestRunner(loopbackOnly).Run(context.Background(), spec); res.OK || strings.Contains(res.Detail, secret) {
		t.Fatalf("http json probe: %+v, want a failure without the response", res)
	}
}
