package probe

import (
	"context"
	"crypto/x509"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestNewRunnerCapabilities(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	roots := x509.NewCertPool()
	allow := mustAllowlist(t, "none")

	bare := NewRunner(allow, clk, "", roots)
	caps := bare.Capabilities()
	for _, want := range []string{capability.ProbeDNS, capability.ProbeTLS, capability.ProbeMultistep, capability.ProbeHTTPJSON} {
		if !capability.Has(caps, want) {
			t.Errorf("capabilities %v miss %s", caps, want)
		}
	}
	if capability.Has(caps, capability.ProbeContainer) {
		t.Errorf("capabilities %v must not include %s without Docker", caps, capability.ProbeContainer)
	}
	if capability.Has(caps, capability.ProbeICMP) != (bare.Pinger != nil) {
		t.Errorf("capabilities %v: %s must be declared exactly when a Pinger is present", caps, capability.ProbeICMP)
	}
	if bare.Clock != clk || bare.RootCAs != roots || bare.Allow != allow {
		t.Error("NewRunner must keep the injected allowlist, clock and root CAs")
	}
	if bare.AllowWrite {
		t.Error("NewRunner must not allow writes; probe_write is set by the caller")
	}
}

// Without a container runtime a container probe fails with a fixed detail
// instead of reaching anything.
func TestNewRunnerWithoutDocker(t *testing.T) {
	r := NewRunner(mustAllowlist(t, "none"), clock.Real(), "nonsense", nil)
	res := r.Run(context.Background(), &ovpv1.ProbeSpec{Kind: "container", Target: "web", TimeoutSec: 5})
	if res.OK || res.Detail != "container: no container runtime available" {
		t.Fatalf("Run() = %+v", res)
	}
}
