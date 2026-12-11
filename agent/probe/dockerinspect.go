//go:build linux && !ovp_lite

package probe

import (
	"context"
	"errors"
	"net"
	"os"
	"syscall"
	"time"

	"github.com/tsix2019/omniviewplus/agent/dockerapi"
	iprobe "github.com/tsix2019/omniviewplus/internal/probe"
)

// dockerInspector answers container probes through the agent's Docker Engine
// API client (the same one the container collector uses): one read-only
// GET /containers/{name}/json per run.
type dockerInspector struct{ c *dockerapi.Client }

// dialSocket connects to the daemon socket once and hangs up; tests replace
// it.
var dialSocket = func(path string) error {
	conn, err := net.DialTimeout("unix", path, 2*time.Second)
	if err == nil {
		conn.Close()
	}
	return err
}

// isDenied reports whether err means this process may not talk to the
// daemon (the check of the containers collector).
func isDenied(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}

// NewDockerInspector returns an inspector for the Docker Engine API at host
// (OVP_DOCKER_HOST). It returns nil when dockerapi rejects the host, the
// host names a unix socket that does not exist, or this process may not
// connect to it: Docker access is opt-in at install time (--enable-docker,
// D1), and without it the agent does not declare probe.container. A daemon
// that is merely down keeps the inspector; the probe then reports the error.
func NewDockerInspector(host string) iprobe.ContainerInspector {
	c, err := dockerapi.New(host)
	if err != nil {
		return nil
	}
	if path := c.SocketPath(); path != "" {
		if _, err := os.Stat(path); err != nil {
			return nil
		}
		if err := dialSocket(path); err != nil && isDenied(err) {
			return nil
		}
	}
	return &dockerInspector{c: c}
}

func (d *dockerInspector) InspectContainer(ctx context.Context, name string) (state, health string, err error) {
	ins, err := d.c.Inspect(ctx, name)
	if errors.Is(err, dockerapi.ErrNotFound) {
		return "", "", errors.New("no such container")
	}
	if err != nil {
		return "", "", err
	}
	if ins.State.Health != nil {
		health = ins.State.Health.Status
	}
	return ins.State.Status, health, nil
}
