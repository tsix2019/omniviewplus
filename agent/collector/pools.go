package collector

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const poolsInterval = 5 * time.Minute

type poolMember struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

type poolInfo struct {
	Type    string       `json:"type"` // zfs | btrfs | md
	Name    string       `json:"name"`
	Health  string       `json:"health"` // ok | degraded | failed
	State   string       `json:"state"`  // raw state text from the tool
	Used    int64        `json:"used"`
	Total   int64        `json:"total"`
	Members []poolMember `json:"members"`

	hasUsed bool
	seen    time.Time // when the data was last read successfully (zero until set by refresh)
}

type poolsSnapshot struct {
	Pools []poolInfo `json:"pools"`
}

var poolHealthValue = map[string]float64{"ok": 0, "degraded": 1, "failed": 2}

func zfsHealth(state string) string {
	switch state {
	case "ONLINE":
		return "ok"
	case "DEGRADED":
		return "degraded"
	default: // FAULTED, UNAVAIL, SUSPENDED, REMOVED, OFFLINE
		return "failed"
	}
}

// parseZpoolList parses `zpool list -Hp -o name,size,allocated,health`.
func parseZpoolList(b []byte) []poolInfo {
	var out []poolInfo
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		// UNAVAIL, FAULTED and SUSPENDED pools print "-" for size and
		// allocated: keep the pool (its health matters most) and just omit
		// the numbers.
		p := poolInfo{Type: "zfs", Name: f[0], Health: zfsHealth(f[3]), State: f[3], Members: []poolMember{}}
		if size, err := strconv.ParseInt(f[1], 10, 64); err == nil {
			p.Total = size
		}
		if alloc, err := strconv.ParseInt(f[2], 10, 64); err == nil {
			p.Used, p.hasUsed = alloc, true
		}
		out = append(out, p)
	}
	return out
}

// parseZpoolStatus returns the vdevs and disks listed in the config section
// of `zpool status <pool>`, without the pool's own row.
func parseZpoolStatus(b []byte) []poolMember {
	out := []poolMember{}
	inTable, first := false, true
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if !inTable {
			if len(f) >= 2 && f[0] == "NAME" && f[1] == "STATE" {
				inTable = true
			}
			continue
		}
		if len(f) == 0 {
			break
		}
		if len(f) < 2 {
			continue // section titles such as "spares" or "cache"
		}
		if first {
			first = false
			continue
		}
		out = append(out, poolMember{Name: f[0], State: f[1]})
	}
	return out
}

// mountUnescape decodes the octal escapes /proc/mounts uses for space, tab,
// newline and backslash.
var mountUnescape = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

// btrfsMounts returns one mount point per btrfs device from /proc/mounts.
func btrfsMounts(b []byte) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[2] != "btrfs" || seen[f[0]] {
			continue
		}
		mp := mountUnescape.Replace(f[1])
		if !strings.HasPrefix(mp, "/") {
			continue
		}
		seen[f[0]] = true
		out = append(out, mp)
	}
	return out
}

func firstInt(s string) int64 {
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0
	}
	n, _ := strconv.ParseInt(f[0], 10, 64)
	return n
}

// parseBtrfsUsage parses `btrfs filesystem usage -b <mount>`.
func parseBtrfsUsage(mount string, b []byte) (poolInfo, bool) {
	p := poolInfo{Type: "btrfs", Name: mount, Health: "ok", State: "OK", Members: []poolMember{}, hasUsed: true}
	var missing int64
	gotSize := false
	seen := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "Device size:"):
			p.Total = firstInt(strings.TrimPrefix(t, "Device size:"))
			gotSize = true
		case strings.HasPrefix(t, "Device missing:"):
			missing = firstInt(strings.TrimPrefix(t, "Device missing:"))
		case strings.HasPrefix(t, "Used:"):
			p.Used = firstInt(strings.TrimPrefix(t, "Used:"))
		case strings.HasPrefix(t, "/dev/"):
			name := strings.TrimPrefix(strings.Fields(t)[0], "/dev/")
			if !seen[name] {
				seen[name] = true
				p.Members = append(p.Members, poolMember{Name: name, State: "ONLINE"})
			}
		}
	}
	if !gotSize {
		return p, false
	}
	if missing > 0 {
		p.Health, p.State = "degraded", "MISSING DEVICE"
		p.Members = append(p.Members, poolMember{Name: "missing", State: "MISSING"})
	}
	return p, true
}

var mdCountRe = regexp.MustCompile(`\[(\d+)/(\d+)\]`)

// parseMdstat parses /proc/mdstat.
func parseMdstat(b []byte) []poolInfo {
	lines := strings.Split(string(b), "\n")
	var out []poolInfo
	for i, line := range lines {
		name, rest, ok := strings.Cut(line, " : ")
		if !ok || !strings.HasPrefix(name, "md") {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		p := poolInfo{Type: "md", Name: name, Health: "ok", State: f[0], Members: []poolMember{}}
		if f[0] != "active" {
			p.Health = "failed"
		}
		for _, tok := range f[1:] {
			dev, flags, ok := strings.Cut(tok, "[")
			if !ok {
				continue // personality ("raid1") or "(auto-read-only)"
			}
			state := "ONLINE"
			switch {
			case strings.Contains(flags, "(F)"):
				state = "FAULTY"
			case strings.Contains(flags, "(S)"):
				state = "SPARE"
			}
			p.Members = append(p.Members, poolMember{Name: dev, State: state})
		}
		if i+1 < len(lines) {
			next := lines[i+1]
			if nf := strings.Fields(next); len(nf) >= 2 && nf[1] == "blocks" {
				if n, err := strconv.ParseInt(nf[0], 10, 64); err == nil {
					p.Total = n * 1024
				}
			}
			if m := mdCountRe.FindStringSubmatch(next); m != nil && p.Health == "ok" {
				want, _ := strconv.Atoi(m[1])
				have, _ := strconv.Atoi(m[2])
				if have < want {
					p.Health = "degraded"
				}
			}
		}
		out = append(out, p)
	}
	return out
}

type poolsCollector struct {
	deepBase
	ref   refresher
	cache sampleCache

	detect sync.Once
	mu     sync.Mutex
	zfs    bool
	btrfs  bool
	md     bool
	prev   map[string]poolInfo // last good result per "type:name", kept across transient tool failures
}

func newPools() *poolsCollector {
	return &poolsCollector{ref: refresher{interval: poolsInterval}}
}

func (c *poolsCollector) Name() string { return "pools" }

func (c *poolsCollector) mdstatPath() string { return filepath.Join(c.opts().ProcRoot, "mdstat") }

func (c *poolsCollector) sources() (zfs, btrfs, md bool) {
	c.detect.Do(func() {
		o := c.opts()
		_, err := os.Stat(c.mdstatPath())
		c.mu.Lock()
		c.zfs = o.Runner.Look("zpool")
		c.btrfs = o.Runner.Look("btrfs")
		c.md = err == nil
		c.mu.Unlock()
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.zfs, c.btrfs, c.md
}

func (c *poolsCollector) Unsupported() []string {
	zfs, btrfs, md := c.sources()
	switch {
	case zfs || btrfs:
		return nil
	case md:
		return []string{metrics.PoolUsed}
	default:
		return poolsMetrics
	}
}

func (c *poolsCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	if !c.SnapshotSupported() {
		return out, nil
	}
	o := c.opts()
	c.ref.kick(o.Clock, o.Inline, c.refresh)
	return c.cache.appendTo(out), nil
}

func (c *poolsCollector) SnapshotKind() string { return capability.KindPools }
func (c *poolsCollector) SnapshotSupported() bool {
	zfs, btrfs, md := c.sources()
	return zfs || btrfs || md
}
func (c *poolsCollector) Snapshot() []byte { return c.cache.snapshot() }

func (c *poolsCollector) refresh(ctx context.Context) {
	o := c.opts()
	zfs, btrfs, md := c.sources()
	pools := []poolInfo{}
	if zfs {
		ps, err := readZFS(ctx, o.Runner, c.previousAt("zfs", o.Clock.Now()))
		if errors.Is(err, execx.ErrNotFound) {
			c.mu.Lock()
			c.zfs = false
			c.mu.Unlock()
		}
		pools = append(pools, ps...)
	}
	if btrfs {
		ps, err := readBtrfs(ctx, o.Runner, o.ProcRoot, hostRoot(runtime.GOOS, os.Getenv("HOST_ROOT")), c.previousAt("btrfs", o.Clock.Now()))
		if errors.Is(err, execx.ErrNotFound) {
			c.mu.Lock()
			c.btrfs = false
			c.mu.Unlock()
		}
		pools = append(pools, ps...)
	}
	if md {
		if b, err := os.ReadFile(c.mdstatPath()); err == nil {
			pools = append(pools, parseMdstat(b)...)
		}
	}
	now := o.Clock.Now()
	for i := range pools {
		if pools[i].seen.IsZero() {
			pools[i].seen = now // freshly read; kept-over entries retain their old time
		}
	}
	c.mu.Lock()
	c.prev = map[string]poolInfo{}
	for _, p := range pools {
		c.prev[p.Type+":"+p.Name] = p
	}
	c.mu.Unlock()
	sort.Slice(pools, func(i, j int) bool {
		if pools[i].Type != pools[j].Type {
			return pools[i].Type < pools[j].Type
		}
		return pools[i].Name < pools[j].Name
	})
	var samples []Sample
	for _, p := range pools {
		label := clipLabel(p.Type + ":" + p.Name)
		samples = append(samples, Sample{Metric: metrics.PoolHealth, Label: label, Value: poolHealthValue[p.Health]})
		if p.hasUsed {
			samples = append(samples, Sample{Metric: metrics.PoolUsed, Label: label, Value: float64(p.Used)})
		}
		if p.Total > 0 {
			samples = append(samples, Sample{Metric: metrics.PoolTotal, Label: label, Value: float64(p.Total)})
		}
	}
	snap, err := json.Marshal(poolsSnapshot{Pools: pools})
	if err != nil {
		return
	}
	c.cache.set(samples, snap)
}

// poolsMaxStale bounds how long a failing tool's last good result is replayed.
const poolsMaxStale = 3 * poolsInterval

// previousAt returns the last good pools of one type, by name, dropping entries
// older than poolsMaxStale so a failing tool cannot replay an old "ok" forever.
func (c *poolsCollector) previousAt(typ string, now time.Time) map[string]poolInfo {
	m := c.previous(typ)
	for k, p := range m {
		if now.Sub(p.seen) > poolsMaxStale {
			delete(m, k)
		}
	}
	return m
}

// previous returns the last good pools of one type, by name.
func (c *poolsCollector) previous(typ string) map[string]poolInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]poolInfo{}
	for k, p := range c.prev {
		if p.Type == typ {
			out[k] = p
		}
	}
	return out
}

func sortedPools(m map[string]poolInfo) []poolInfo {
	out := make([]poolInfo, 0, len(m))
	for _, p := range m {
		out = append(out, p)
	}
	return out
}

// readZFS lists pools. When zpool fails transiently (timeout, non-zero exit)
// the previous result is returned instead of an empty one.
func readZFS(ctx context.Context, r execx.Runner, prev map[string]poolInfo) ([]poolInfo, error) {
	res, err := r.Run(ctx, "zpool", "list", "-Hp", "-o", "name,size,allocated,health")
	if errors.Is(err, execx.ErrNotFound) {
		return nil, err
	}
	if err != nil || res.ExitCode != 0 {
		return sortedPools(prev), nil
	}
	pools := parseZpoolList(res.Stdout)
	for i := range pools {
		if strings.HasPrefix(pools[i].Name, "-") {
			continue // never pass something that looks like an option
		}
		st, err := r.Run(ctx, "zpool", "status", pools[i].Name)
		if errors.Is(err, execx.ErrNotFound) {
			return nil, err
		}
		if err == nil && st.ExitCode == 0 {
			pools[i].Members = parseZpoolStatus(st.Stdout)
		} else if old, ok := prev["zfs:"+pools[i].Name]; ok {
			pools[i].Members = old.Members
		}
	}
	return pools, nil
}

// readBtrfs lists btrfs mounts from procRoot/mounts. With HOST_ROOT set (Docker
// install) those mount points are host paths, so the command runs on
// root+mountpoint while the pool keeps the host path as its name.
func readBtrfs(ctx context.Context, r execx.Runner, procRoot, root string, prev map[string]poolInfo) ([]poolInfo, error) {
	mounts, err := os.ReadFile(filepath.Join(procRoot, "mounts"))
	if err != nil {
		return sortedPools(prev), nil
	}
	var out []poolInfo
	for _, mp := range btrfsMounts(mounts) {
		res, err := r.Run(ctx, "btrfs", "filesystem", "usage", "-b", root+mp)
		if errors.Is(err, execx.ErrNotFound) {
			return nil, err
		}
		if err == nil && res.ExitCode == 0 {
			if p, ok := parseBtrfsUsage(mp, res.Stdout); ok {
				out = append(out, p)
				continue
			}
		}
		if old, ok := prev["btrfs:"+mp]; ok {
			out = append(out, old) // transient failure: keep the last good result
		}
	}
	return out, nil
}
