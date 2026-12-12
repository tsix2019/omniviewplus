//go:build linux && !ovp_lite

package probe

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/dockerapi/dockertest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/capability"
)

func TestDockerInspector(t *testing.T) {
	fake := dockertest.New(
		&dockertest.Container{ID: "abc", Name: "web", Image: "nginx", State: "running", Health: "healthy"},
		&dockertest.Container{ID: "def", Name: "db", Image: "postgres", State: "exited"},
	)
	t.Cleanup(fake.Close)
	ins := NewDockerInspector(fake.Host())
	if ins == nil {
		t.Fatal("NewDockerInspector(tcp://…) = nil")
	}
	ctx := context.Background()

	if state, health, err := ins.InspectContainer(ctx, "web"); err != nil || state != "running" || health != "healthy" {
		t.Errorf("web = %q, %q, %v", state, health, err)
	}
	if state, health, err := ins.InspectContainer(ctx, "db"); err != nil || state != "exited" || health != "" {
		t.Errorf("db = %q, %q, %v", state, health, err)
	}
	if _, _, err := ins.InspectContainer(ctx, "gone"); err == nil || err.Error() != "no such container" {
		t.Errorf("gone: err = %v, want no such container", err)
	}
}

func TestDockerInspectorDaemonGone(t *testing.T) {
	fake := dockertest.New(&dockertest.Container{ID: "abc", Name: "web", Image: "nginx", State: "running"})
	ins := NewDockerInspector(fake.Host())
	fake.Close()
	if _, _, err := ins.InspectContainer(context.Background(), "web"); err == nil {
		t.Error("a daemon that is gone must yield an error")
	}
}

func TestDockerInspectorUnavailable(t *testing.T) {
	for _, host := range []string{"", "npipe:////./pipe/docker_engine", "nonsense"} {
		if ins := NewDockerInspector(host); ins != nil {
			t.Errorf("NewDockerInspector(%q) = %v, want nil", host, ins)
		}
	}
}

// A socket that is missing at start-up may appear later (the runtime starts
// after the agent, or is installed later): probe.container is declared from
// the moment it can be reached, so the next Hello announces it.
func TestDockerSocketAppearingLaterIsDeclared(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docker.sock")
	r := NewRunner(mustAllowlist(t, "none"), clock.Real(), "unix://"+path, nil)
	if capability.Has(r.Capabilities(), capability.ProbeContainer) {
		t.Fatalf("capabilities %v must not include %s while the socket is missing", r.Capabilities(), capability.ProbeContainer)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	if !capability.Has(r.Capabilities(), capability.ProbeContainer) {
		t.Fatalf("capabilities %v must include %s once the socket exists", r.Capabilities(), capability.ProbeContainer)
	}
}

// Once the socket has been seen, probe.container stays declared, like the
// containers collector's capability: a socket that is briefly missing when
// the agent reconnects (dockerd restarting while the hub restarts) must not
// drop every container probe for the whole next connection.
func TestDockerSocketOnceSeenStaysDeclared(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	r := NewRunner(mustAllowlist(t, "none"), clock.Real(), "unix://"+path, nil)
	if !capability.Has(r.Capabilities(), capability.ProbeContainer) {
		t.Fatalf("capabilities %v must include %s while the socket exists", r.Capabilities(), capability.ProbeContainer)
	}
	ln.Close()
	os.Remove(path)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the socket is still there")
	}
	if !capability.Has(r.Capabilities(), capability.ProbeContainer) {
		t.Fatalf("capabilities %v must keep %s after the socket has been seen once", r.Capabilities(), capability.ProbeContainer)
	}
}

// listenUnix serves a unix socket that accepts and closes connections.
func listenUnix(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	return path
}

// The default install does not add the agent to the docker group (D1): the
// socket exists but connecting is refused. The probe is then not available,
// so probe.container is not declared.
func TestDockerInspectorPermissionDenied(t *testing.T) {
	path := listenUnix(t)
	if NewDockerInspector("unix://"+path) == nil {
		t.Fatal("a socket that accepts connections must be usable")
	}

	orig := dialSocket
	t.Cleanup(func() { dialSocket = orig })
	dialSocket = func(string) error {
		return &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.EACCES)}
	}
	if ins := NewDockerInspector("unix://" + path); ins != nil {
		t.Error("a socket we may not connect to must not be usable")
	}
	r := NewRunner(mustAllowlist(t, "none"), clock.Real(), "unix://"+path, nil)
	if capability.Has(r.Capabilities(), capability.ProbeContainer) {
		t.Errorf("capabilities %v must not include %s when Docker access is denied", r.Capabilities(), capability.ProbeContainer)
	}

	// A daemon that is down (connection refused) is not a permission
	// problem: it may come back, and the probe reports it when it runs.
	dialSocket = func(string) error {
		return &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	}
	if NewDockerInspector("unix://"+path) == nil {
		t.Error("a refused connection must keep the socket usable")
	}
}

// The real check, as an unprivileged user: a socket without permission for
// us. Root bypasses file permissions, so the test needs a normal user.
func TestDockerInspectorRealPermissionDenied(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may connect to any socket")
	}
	path := listenUnix(t)
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if ins := NewDockerInspector("unix://" + path); ins != nil {
		t.Error("a socket without permission must not be usable")
	}
}

func TestNewRunnerWithDocker(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	fake := dockertest.New(&dockertest.Container{ID: "abc", Name: "web", Image: "nginx", State: "running"})
	t.Cleanup(fake.Close)
	withDocker := NewRunner(mustAllowlist(t, "none"), clk, fake.Host(), nil)
	if !capability.Has(withDocker.Capabilities(), capability.ProbeContainer) {
		t.Errorf("capabilities %v must include %s", withDocker.Capabilities(), capability.ProbeContainer)
	}
}
