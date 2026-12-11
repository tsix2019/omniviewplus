package probe

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type allowFunc func(kind, target string) bool

func (f allowFunc) Allowed(kind, target string) bool { return f(kind, target) }

// loopbackOnly allows loopback IP literals and nothing else (no host names).
var loopbackOnly Allowlist = allowFunc(func(_, target string) bool {
	ip := net.ParseIP(target)
	return ip != nil && ip.IsLoopback()
})

var denyEverything Allowlist = allowFunc(func(string, string) bool { return false })

// staticResolver resolves every host name to the same addresses.
type staticResolver []string

func (s staticResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	out := make([]netip.Addr, 0, len(s))
	for _, a := range s {
		out = append(out, netip.MustParseAddr(a))
	}
	return out, nil
}

func newTestRunner(allow Allowlist) *Runner {
	return &Runner{Allow: allow, Clock: clock.NewFake(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))}
}

func TestPin(t *testing.T) {
	byName := allowFunc(func(_, target string) bool { return target == "db.internal" })
	tests := []struct {
		name    string
		allow   Allowlist
		res     Resolver
		host    string
		want    string // "" means an error is expected
		blocked bool
	}{
		{"allowed literal", loopbackOnly, nil, "127.0.0.1", "127.0.0.1", false},
		{"allowed v6 literal", loopbackOnly, nil, "::1", "::1", false},
		{"mapped literal is unmapped", loopbackOnly, nil, "::ffff:127.0.0.1", "127.0.0.1", false},
		{"blocked literal", loopbackOnly, nil, "203.0.113.7", "", true},
		{"first allowed address wins", loopbackOnly, staticResolver{"203.0.113.7", "127.0.0.9"}, "gw.test", "127.0.0.9", false},
		{"no resolved address allowed", loopbackOnly, staticResolver{"203.0.113.7"}, "gw.test", "", true},
		{"host allowed by name", byName, staticResolver{"203.0.113.7"}, "db.internal", "203.0.113.7", false},
		{"empty resolution is an error, not a block", loopbackOnly, staticResolver{}, "gw.test", "", false},
		{"nil allowlist blocks", nil, nil, "127.0.0.1", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &Runner{Allow: tt.allow, Resolver: tt.res}
			ip, err := r.pin(context.Background(), "tls", tt.host)
			if tt.want != "" {
				if err != nil || !ip.Equal(net.ParseIP(tt.want)) {
					t.Fatalf("pin() = %v, %v; want %s", ip, err, tt.want)
				}
				return
			}
			if err == nil || errors.Is(err, errBlocked) != tt.blocked {
				t.Fatalf("pin() = %v, %v; want error with blocked = %v", ip, err, tt.blocked)
			}
		})
	}
}

// New probe kinds rely on the phase-1 allowlist accepting any kind string
// and bare IP literals or host names as the target.
func TestPhase1AllowlistWithNewKinds(t *testing.T) {
	local := mustAllow(t, "local")
	for _, kind := range []string{"icmp", "dns", "tls", "multistep"} {
		if !local.Allowed(kind, "127.0.0.1") || !local.Allowed(kind, "192.168.1.1") {
			t.Errorf("local must allow private addresses for %s", kind)
		}
		if local.Allowed(kind, "8.8.8.8") || local.Allowed(kind, "example.com") {
			t.Errorf("local must not allow public targets for %s", kind)
		}
	}
	if !mustAllow(t, "example.com").Allowed("tls", "example.com") {
		t.Error("a listed host name must be allowed by name")
	}
}

func TestRunnerFallsBackToPhase1Kinds(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	spec := &ovpv1.ProbeSpec{Id: 1, Kind: KindTCP, Target: ln.Addr().String(), IntervalSec: 60, TimeoutSec: 5}

	if res := newTestRunner(mustAllow(t, "local")).Run(context.Background(), spec); !res.OK {
		t.Fatalf("tcp through Runner: %+v, want OK", res)
	}
	if res := Run(context.Background(), spec, mustAllow(t, "local")); !res.OK {
		t.Fatalf("tcp through Run: %+v, want OK", res)
	}

	res := newTestRunner(mustAllow(t, "none")).Run(context.Background(), spec)
	if res.OK || res.Detail != "blocked by agent allowlist" {
		t.Fatalf("blocked tcp: %+v", res)
	}
	hub := newTestRunner(mustAllow(t, "none"))
	hub.BlockedDetail = "blocked by hub allowlist"
	if res := hub.Run(context.Background(), spec); res.OK || res.Detail != "blocked by hub allowlist" {
		t.Fatalf("blocked tcp on the hub: %+v", res)
	}
	if res := (&Runner{}).Run(context.Background(), spec); res.OK || res.Detail != "blocked by agent allowlist" {
		t.Fatalf("nil allowlist: %+v, want blocked", res)
	}
}

func TestRunnerUsesRegisteredExecutor(t *testing.T) {
	var sawDeadline bool
	executors["p2test"] = func(r *Runner, ctx context.Context, spec *ovpv1.ProbeSpec) Result {
		_, sawDeadline = ctx.Deadline()
		return Result{Detail: "line one\nline two", Value: 3, HasValue: true}
	}
	defer delete(executors, "p2test")

	res := newTestRunner(loopbackOnly).Run(context.Background(), &ovpv1.ProbeSpec{Kind: "p2test", TimeoutSec: 5})
	if !sawDeadline {
		t.Error("the executor must run under the probe timeout")
	}
	if res.OK || res.Detail != "line oneline two" || !res.HasValue || res.Value != 3 {
		t.Errorf("Run() = %+v, want the executor's result with a cleaned detail", res)
	}

	// Replace the real http_json executor for this test only.
	saved, had := executors["http_json"]
	executors["http_json"] = func(*Runner, context.Context, *ovpv1.ProbeSpec) Result { return Result{OK: true, Detail: "json"} }
	defer func() {
		if had {
			executors["http_json"] = saved
		} else {
			delete(executors, "http_json")
		}
	}()
	res = newTestRunner(loopbackOnly).Run(context.Background(), &ovpv1.ProbeSpec{Kind: KindHTTP, Target: "http://127.0.0.1:1/", JsonPath: "a", TimeoutSec: 1})
	if res.Detail != "json" {
		t.Errorf("http with json_path must use the http_json executor, got %+v", res)
	}
}

func TestFail(t *testing.T) {
	r := &Runner{}
	if res := r.fail("tls", errBlocked); res.Detail != "blocked by agent allowlist" {
		t.Errorf("fail(blocked) = %+v", res)
	}
	r.BlockedDetail = "blocked by hub allowlist"
	if res := r.fail("tls", errBlocked); res.Detail != "blocked by hub allowlist" {
		t.Errorf("fail(blocked) on the hub = %+v", res)
	}
	if res := r.fail("tls", errors.New("boom")); res.OK || res.Detail != "tls: boom" {
		t.Errorf("fail(other) = %+v", res)
	}
}

func TestRequiredCapability(t *testing.T) {
	tests := []struct {
		kind string
		json bool
		want string
	}{
		{"http", false, ""},
		{"http", true, capability.ProbeHTTPJSON},
		{"tcp", false, ""},
		{"process", false, ""},
		{"icmp", false, capability.ProbeICMP},
		{"dns", false, capability.ProbeDNS},
		{"tls", false, capability.ProbeTLS},
		{"container", false, capability.ProbeContainer},
		{"multistep", false, capability.ProbeMultistep},
		{"domain", false, ""},
		{"push", false, ""},
	}
	for _, tt := range tests {
		if got := RequiredCapability(tt.kind, tt.json); got != tt.want {
			t.Errorf("RequiredCapability(%q, %v) = %q, want %q", tt.kind, tt.json, got, tt.want)
		}
	}
}

type nopPinger struct{}

func (nopPinger) Ping(context.Context, net.IP, int, time.Duration) (int, time.Duration, error) {
	return 0, 0, nil
}

func TestSupportsAndCapabilitiesFollowExecutors(t *testing.T) {
	r := &Runner{}
	for _, spec := range []*ovpv1.ProbeSpec{{Kind: "http"}, {Kind: "tcp"}, {Kind: "process"}} {
		if !r.Supports(spec) {
			t.Errorf("phase-1 kind %s must always be supported", spec.Kind)
		}
	}
	if r.Supports(&ovpv1.ProbeSpec{Kind: "nope"}) {
		t.Error("an unknown kind must not be supported")
	}

	// An executor that needs a backend is only advertised when the backend is set.
	saved, had := executors["icmp"]
	executors["icmp"] = func(*Runner, context.Context, *ovpv1.ProbeSpec) Result { return Result{} }
	defer func() {
		if had {
			executors["icmp"] = saved
		} else {
			delete(executors, "icmp")
		}
	}()
	icmp := &ovpv1.ProbeSpec{Kind: "icmp"}
	if r.Supports(icmp) || capability.Has(r.Capabilities(), capability.ProbeICMP) {
		t.Error("icmp must not be supported without a Pinger")
	}
	r.Pinger = nopPinger{}
	if !r.Supports(icmp) || !capability.Has(r.Capabilities(), capability.ProbeICMP) {
		t.Error("icmp must be supported with a Pinger")
	}
}

func TestRunnerRecoversExecutorPanic(t *testing.T) {
	executors["p2panic"] = func(*Runner, context.Context, *ovpv1.ProbeSpec) Result { panic("boom") }
	defer delete(executors, "p2panic")
	res := newTestRunner(loopbackOnly).Run(context.Background(), &ovpv1.ProbeSpec{Kind: "p2panic", TimeoutSec: 1})
	if res.OK || res.Detail != "p2panic: internal error" {
		t.Fatalf("Run() = %+v, want a failed result", res)
	}

	// With a logger the panic is logged, with the probe it belongs to.
	var buf bytes.Buffer
	r := newTestRunner(loopbackOnly)
	r.Log = slog.New(slog.NewTextHandler(&buf, nil))
	res = r.Run(context.Background(), &ovpv1.ProbeSpec{Id: 42, Kind: "p2panic", TimeoutSec: 1})
	if res.OK || res.Detail != "p2panic: internal error" {
		t.Fatalf("Run() with a logger = %+v, want a failed result", res)
	}
	for _, want := range []string{"level=ERROR", "probe executor panicked", "kind=p2panic", "probe_id=42", "panic=boom", "stack="} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, buf.String())
		}
	}
}
