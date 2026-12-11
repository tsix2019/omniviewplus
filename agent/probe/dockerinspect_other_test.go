//go:build !linux || ovp_lite

package probe

import (
	"testing"

	"github.com/tsix2019/omniviewplus/agent/dockerapi/dockertest"
)

// Container probes exist only in the full Linux build, so the Docker client
// is not linked into the other agents.
func TestDockerInspectorIsLinuxOnly(t *testing.T) {
	fake := dockertest.New(&dockertest.Container{ID: "abc", Name: "web", Image: "nginx", State: "running"})
	t.Cleanup(fake.Close)
	if ins := NewDockerInspector(fake.Host()); ins != nil {
		t.Errorf("NewDockerInspector = %v, want nil outside the full Linux build", ins)
	}
}
