package collector

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// Explainer is implemented by collectors that can say why some of their
// metrics are unsupported. ovp-agent diagnose prints the reason; the hub
// never sees it. UnsupportedReason returns "" when nothing is unsupported.
// Like Unsupported, it may run the collector's one-time detection.
type Explainer interface {
	UnsupportedReason() string
}

var (
	_ Explainer = unsupportedOnly{}
	_ Explainer = (*sensorsCollector)(nil)
	_ Explainer = (*gpuCollector)(nil)
	_ Explainer = (*smartCollector)(nil)
	_ Explainer = (*poolsCollector)(nil)
	_ Explainer = (*containersCollector)(nil)
	_ Explainer = (*servicesCollector)(nil)
)

func (u unsupportedOnly) UnsupportedReason() string {
	if liteBuild {
		return "left out of the low-resource (ovp_lite) build"
	}
	return "not available on " + runtime.GOOS
}

func (c *sensorsCollector) UnsupportedReason() string {
	unsup := c.Unsupported()
	root := c.opts().SysRoot
	switch len(unsup) {
	case 0:
		return ""
	case 2:
		return fmt.Sprintf("no temperature or fan sensor under %s or %s",
			filepath.ToSlash(filepath.Join(root, "class", "hwmon")), filepath.ToSlash(filepath.Join(root, "class", "thermal")))
	}
	if unsup[0] == metrics.FanRPM {
		return fmt.Sprintf("no fan sensor under %s", filepath.ToSlash(filepath.Join(root, "class", "hwmon")))
	}
	return fmt.Sprintf("no temperature sensor under %s or %s",
		filepath.ToSlash(filepath.Join(root, "class", "hwmon")), filepath.ToSlash(filepath.Join(root, "class", "thermal")))
}

func (c *gpuCollector) UnsupportedReason() string {
	nvidia, amd, intel := c.vendors()
	switch {
	case nvidia || amd:
		return ""
	case intel:
		return "intel_gpu_top reports neither GPU memory nor temperature"
	}
	if runtime.GOOS != "linux" {
		return "nvidia-smi not found"
	}
	return fmt.Sprintf("found neither nvidia-smi, intel_gpu_top nor an AMD card under %s",
		filepath.ToSlash(filepath.Join(c.opts().SysRoot, "class", "drm")))
}

func (c *smartCollector) UnsupportedReason() string {
	if c.available() {
		return ""
	}
	if !c.present {
		return fmt.Sprintf("%s not found; install smartmontools or set OVP_SMARTCTL", c.opts().Smartctl)
	}
	return "smartctl may not open the disks; re-run the installer with --enable-smart (makes the agent root-equivalent)"
}

func (c *poolsCollector) UnsupportedReason() string {
	zfs, btrfs, md := c.sources()
	switch {
	case zfs || btrfs:
		return ""
	case md:
		return "md arrays report no usage; pool.used needs zpool or btrfs"
	}
	return fmt.Sprintf("found neither zpool, btrfs nor %s", filepath.ToSlash(c.mdstatPath()))
}

func (c *containersCollector) UnsupportedReason() string {
	if c.ok() {
		return ""
	}
	switch {
	case c.cli == nil:
		return fmt.Sprintf("docker_host %q is not a unix://, tcp:// or http:// address", c.opts().DockerHost)
	case c.denied.Load():
		return fmt.Sprintf("permission denied on %s; re-run the installer with --enable-docker (makes the agent root-equivalent)", c.cli.SocketPath())
	case c.cli.SocketPath() != "":
		return fmt.Sprintf("no container runtime socket at %s (set OVP_DOCKER_HOST for Podman)", c.cli.SocketPath())
	}
	return "the container runtime cannot be reached"
}

func (c *servicesCollector) UnsupportedReason() string {
	units, pm := c.sources()
	if units && pm != nil {
		return ""
	}
	contained := c.containerized
	if contained == nil {
		contained = func() bool {
			return installtype.FromEnv(os.Getenv("OVP_INSTALL_TYPE")) == installtype.Docker || os.Getenv("HOST_ROOT") != ""
		}
	}
	if contained() {
		return "the agent runs in a container and cannot see the host's services and packages"
	}
	var why []string
	if !units {
		why = append(why, "systemd is not running or systemctl is missing")
	}
	if pm == nil {
		names := make([]string, len(pkgManagers))
		for i, m := range pkgManagers {
			names[i] = m.name
		}
		why = append(why, "no supported package manager ("+strings.Join(names, ", ")+")")
	}
	return strings.Join(why, "; ")
}
