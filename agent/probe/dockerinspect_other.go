//go:build !linux || ovp_lite

package probe

import iprobe "github.com/tsix2019/omniviewplus/internal/probe"

// NewDockerInspector returns nil: container probes exist only in the full
// Linux build, which keeps the Docker client out of the other agents.
func NewDockerInspector(string) iprobe.ContainerInspector { return nil }
