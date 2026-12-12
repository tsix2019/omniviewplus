package probe

import (
	"context"
	"errors"
	"testing"

	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type fakeInspector struct {
	state, health string
	err           error
	asked         string
}

func (f *fakeInspector) InspectContainer(_ context.Context, name string) (string, string, error) {
	f.asked = name
	return f.state, f.health, f.err
}

func TestContainerProbe(t *testing.T) {
	tests := []struct {
		name   string
		ins    *fakeInspector
		ok     bool
		detail string
	}{
		{"running without health check", &fakeInspector{state: "running"}, true, "running"},
		{"running and healthy", &fakeInspector{state: "running", health: "healthy"}, true, "running, healthy"},
		{"running and starting", &fakeInspector{state: "running", health: "starting"}, true, "running, starting"},
		{"running but unhealthy", &fakeInspector{state: "running", health: "unhealthy"}, false, "container health: unhealthy"},
		{"exited", &fakeInspector{state: "exited"}, false, "container state: exited"},
		{"restarting", &fakeInspector{state: "restarting", health: "healthy"}, false, "container state: restarting"},
		{"missing", &fakeInspector{err: errors.New("no such container")}, false, "container: no such container"},
	}
	spec := &ovpv1.ProbeSpec{Id: 1, Kind: "container", Target: "nginx-proxy", IntervalSec: 60, TimeoutSec: 5}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newTestRunner(denyEverything) // the allowlist does not apply to container probes
			r.Containers = tt.ins
			res := r.Run(context.Background(), spec)
			if res.OK != tt.ok || res.Detail != tt.detail || res.HasValue {
				t.Fatalf("Run() = %+v, want ok=%v detail=%q", res, tt.ok, tt.detail)
			}
			if tt.ins.asked != "nginx-proxy" {
				t.Errorf("inspected %q, want nginx-proxy", tt.ins.asked)
			}
		})
	}
}

func TestContainerProbeWithoutRuntime(t *testing.T) {
	res := newTestRunner(loopbackOnly).Run(context.Background(), &ovpv1.ProbeSpec{Kind: "container", Target: "nginx", TimeoutSec: 5})
	if res.OK || res.Detail != "container: no container runtime available" {
		t.Fatalf("Run() = %+v", res)
	}
}

// Names the containers collector and the Docker client would refuse never
// reach the runtime (validate.ContainerName, as in ProbeSpec validation).
func TestContainerProbeRefusesInvalidNames(t *testing.T) {
	for _, name := range []string{"", ".", "..", "../containers/x", "a/b", "web?x=1", "-web", "web name", "x#y"} {
		ins := &fakeInspector{state: "running"}
		r := newTestRunner(loopbackOnly)
		r.Containers = ins
		res := r.Run(context.Background(), &ovpv1.ProbeSpec{Kind: "container", Target: name, TimeoutSec: 5})
		if res.OK || res.Detail != "container: invalid container name" {
			t.Errorf("target %q: Run() = %+v", name, res)
		}
		if ins.asked != "" {
			t.Errorf("target %q reached the runtime", name)
		}
	}
}

// availInspector is an inspector that can say it is unavailable for now.
type availInspector struct {
	fakeInspector
	up bool
}

func (a *availInspector) Available() bool { return a.up }

// An inspector that reports availability is declared only while it is
// available; one without the method is declared whenever it is set.
func TestContainerCapabilityFollowsInspectorAvailability(t *testing.T) {
	ins := &availInspector{}
	r := &Runner{Containers: ins}
	if capability.Has(r.Capabilities(), capability.ProbeContainer) {
		t.Fatalf("capabilities %v must not include %s while the inspector is unavailable", r.Capabilities(), capability.ProbeContainer)
	}
	ins.up = true
	if !capability.Has(r.Capabilities(), capability.ProbeContainer) {
		t.Fatalf("capabilities %v must include %s once the inspector is available", r.Capabilities(), capability.ProbeContainer)
	}
	plain := &Runner{Containers: &fakeInspector{}}
	if !capability.Has(plain.Capabilities(), capability.ProbeContainer) {
		t.Fatalf("capabilities %v must include %s for an inspector without Available", plain.Capabilities(), capability.ProbeContainer)
	}
}
