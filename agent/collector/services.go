package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	unitsInterval = 5 * time.Minute
	pkgInterval   = 6 * time.Hour
)

var systemctlArgs = []string{"list-units", "--state=failed", "--output=json", "--no-pager", "--no-legend", "--plain"}

type failedUnit struct {
	Unit        string `json:"unit"`
	Description string `json:"description"`
}

type servicesSnapshot struct {
	FailedUnits []failedUnit `json:"failed_units"`
	PkgManager  string       `json:"pkg_manager"`
	PkgUpdates  int          `json:"pkg_updates"` // -1: unknown
}

// parseFailedUnits accepts the JSON array of recent systemd versions and the
// plain table of older ones. The result is never nil.
func parseFailedUnits(b []byte) []failedUnit {
	out := []failedUnit{}
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var rows []failedUnit
		if json.Unmarshal(trimmed, &rows) == nil {
			out = append(out, rows...)
		}
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(strings.TrimLeft(line, "●* \t"))
		// unit load active sub description…
		if len(f) < 4 || !strings.Contains(f[0], ".") || f[2] != "failed" {
			continue
		}
		out = append(out, failedUnit{Unit: f[0], Description: strings.Join(f[4:], " ")})
	}
	return out
}

func countLines(b []byte, match func(line string) bool) int {
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		if match(line) {
			n++
		}
	}
	return n
}

func countApt(res execx.Result) int {
	return countLines(res.Stdout, func(l string) bool { return strings.Contains(l, "[upgradable from:") })
}

// countDnf: exit code 0 means no updates, 100 means updates are listed.
func countDnf(res execx.Result) int {
	switch res.ExitCode {
	case 0:
		return 0
	case 100:
	default:
		return -1
	}
	n := 0
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Obsoleting") {
			break
		}
		if len(strings.Fields(line)) == 3 {
			n++
		}
	}
	return n
}

func countApk(res execx.Result) int {
	return countLines(res.Stdout, func(l string) bool { return strings.Contains(l, " < ") })
}

func countOpkg(res execx.Result) int {
	return countLines(res.Stdout, func(l string) bool { return strings.Count(l, " - ") >= 2 })
}

type pkgManager struct {
	name  string
	args  []string
	count func(execx.Result) int // -1: could not tell
}

// In order of preference; the first one found is used.
var pkgManagers = []pkgManager{
	{"apt", []string{"list", "--upgradable"}, countApt},
	{"dnf", []string{"-q", "check-update"}, countDnf},
	{"apk", []string{"version", "-l", "<"}, countApk},
	{"opkg", []string{"list-upgradable"}, countOpkg},
}

type servicesCollector struct {
	deepBase
	unitsRef refresher
	pkgRef   refresher

	// booted reports whether the machine was booted with systemd.
	booted func() bool
	// containerized reports whether the agent sees a container instead of the
	// host (Docker install or HOST_ROOT set); nil checks the environment. In
	// that case systemctl and the package manager would describe the
	// container, so the collector is unsupported rather than misleading.
	containerized func() bool

	detect sync.Once
	mu     sync.Mutex
	units  bool        // systemctl usable
	pm     *pkgManager // nil: none found

	haveUnits bool
	failed    []failedUnit
	pkgCount  int
}

func newServices() *servicesCollector {
	return &servicesCollector{
		unitsRef: refresher{interval: unitsInterval},
		pkgRef:   refresher{interval: pkgInterval},
		pkgCount: -1,
	}
}

func (c *servicesCollector) Name() string { return "services" }

func (c *servicesCollector) sources() (units bool, pm *pkgManager) {
	c.detect.Do(func() {
		o := c.opts()
		contained := c.containerized
		if contained == nil {
			contained = func() bool {
				return installtype.FromEnv(os.Getenv("OVP_INSTALL_TYPE")) == installtype.Docker || os.Getenv("HOST_ROOT") != ""
			}
		}
		if contained() {
			return
		}
		booted := c.booted
		if booted == nil {
			booted = func() bool {
				_, err := os.Stat("/run/systemd/system")
				return err == nil
			}
		}
		c.mu.Lock()
		c.units = booted() && o.Runner.Look("systemctl")
		for i := range pkgManagers {
			if o.Runner.Look(pkgManagers[i].name) {
				c.pm = &pkgManagers[i]
				break
			}
		}
		c.mu.Unlock()
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.units, c.pm
}

func (c *servicesCollector) Unsupported() []string {
	units, pm := c.sources()
	var out []string
	if !units {
		out = append(out, metrics.SvcFailed)
	}
	if pm == nil {
		out = append(out, metrics.PkgUpdates)
	}
	return out
}

func (c *servicesCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	units, pm := c.sources()
	o := c.opts()
	if units {
		c.unitsRef.kick(o.Clock, o.Inline, c.refreshUnits)
	}
	if pm != nil {
		c.pkgRef.kick(o.Clock, o.Inline, c.refreshPkgs)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.units && c.haveUnits {
		out = append(out, Sample{Metric: metrics.SvcFailed, Value: float64(len(c.failed))})
	}
	if c.pm != nil && c.pkgCount >= 0 {
		out = append(out, Sample{Metric: metrics.PkgUpdates, Value: float64(c.pkgCount)})
	}
	return out, nil
}

func (c *servicesCollector) refreshUnits(ctx context.Context) {
	res, err := c.opts().Runner.Run(ctx, "systemctl", systemctlArgs...)
	c.mu.Lock()
	defer c.mu.Unlock()
	if errors.Is(err, execx.ErrNotFound) {
		c.units, c.haveUnits, c.failed = false, false, nil
		return
	}
	if err != nil || res.ExitCode != 0 {
		return // keep the previous list
	}
	c.failed, c.haveUnits = parseFailedUnits(res.Stdout), true
}

func (c *servicesCollector) refreshPkgs(ctx context.Context) {
	_, pm := c.sources()
	if pm == nil {
		return
	}
	res, err := c.opts().Runner.Run(ctx, pm.name, pm.args...)
	c.mu.Lock()
	defer c.mu.Unlock()
	if errors.Is(err, execx.ErrNotFound) {
		c.pm, c.pkgCount = nil, -1
		return
	}
	if err != nil {
		return
	}
	if n := pm.count(res); n >= 0 {
		c.pkgCount = n
	}
}

func (c *servicesCollector) SnapshotKind() string { return capability.KindServices }

func (c *servicesCollector) SnapshotSupported() bool {
	units, pm := c.sources()
	return units || pm != nil
}

func (c *servicesCollector) Snapshot() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.haveUnits && c.pkgCount < 0 {
		return nil
	}
	snap := servicesSnapshot{FailedUnits: []failedUnit{}, PkgUpdates: c.pkgCount}
	if c.haveUnits {
		snap.FailedUnits = c.failed
	}
	if c.pm != nil {
		snap.PkgManager = c.pm.name
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return nil
	}
	return b
}
