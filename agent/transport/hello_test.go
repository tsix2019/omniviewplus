package transport

import (
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// The Hello is built again for every connection, so a capability that
// appears while the agent runs (a container runtime socket that shows up
// after start-up) reaches the hub on the next reconnect.
func TestReconnectSendsRebuiltHello(t *testing.T) {
	var caps atomic.Pointer[[]string]
	first := []string{"snapshot.smart"}
	caps.Store(&first)
	var builds atomic.Int32
	h := newHarness(t, func(_ *harness, o *Options) {
		o.BuildHello = func() *ovpv1.Hello {
			builds.Add(1)
			return &ovpv1.Hello{AgentVersion: "0.1.0", Hostname: "box", Os: "linux", Arch: "amd64", Capabilities: *caps.Load()}
		}
	})
	hc := h.hub.accept()
	hello := recv(t, hc.hellos, "Hello")
	if !reflect.DeepEqual(hello.GetCapabilities(), first) || hello.GetProtocol() != 1 {
		t.Fatalf("first Hello = %v", hello)
	}
	hc.welcome("")
	recv(t, h.welcomes, "OnWelcome")

	second := []string{"snapshot.smart", "snapshot.containers", "logs.container"}
	caps.Store(&second)
	hc.drop()
	recv(t, h.disc, "disconnect")
	h.advance(time.Second)
	hc2 := h.hub.accept()
	hello2 := recv(t, hc2.hellos, "Hello")
	if !reflect.DeepEqual(hello2.GetCapabilities(), second) || hello2.GetProtocol() != 1 {
		t.Fatalf("Hello after the reconnect = %v, want capabilities %v", hello2, second)
	}
	if n := builds.Load(); n != 2 {
		t.Fatalf("BuildHello ran %d times, want once per connection", n)
	}
}

// A builder that has nothing better returns nil: the last Hello is sent again.
func TestNilBuiltHelloFallsBackToTheLastOne(t *testing.T) {
	var calls atomic.Int32
	h := newHarness(t, func(_ *harness, o *Options) {
		o.BuildHello = func() *ovpv1.Hello {
			if calls.Add(1) == 1 {
				return &ovpv1.Hello{AgentVersion: "0.1.0", Hostname: "built", Os: "linux", Arch: "amd64"}
			}
			return nil
		}
	})
	hc := h.hub.accept()
	if got := recv(t, hc.hellos, "Hello"); got.GetHostname() != "built" {
		t.Fatalf("first Hello = %v", got)
	}
	hc.drop()
	recv(t, h.disc, "disconnect")
	h.advance(time.Second)
	hc2 := h.hub.accept()
	if got := recv(t, hc2.hellos, "Hello"); got.GetHostname() != "built" || got.GetProtocol() != 1 {
		t.Fatalf("Hello after a nil build = %v, want the previous one", got)
	}
}
