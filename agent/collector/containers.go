package collector

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/tsix2019/omniviewplus/agent/dockerapi"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	containersInterval = 10 * time.Second // lower bound even during 1-second boosts
	maxContainers      = 200
	containersProbe    = 5 * time.Minute // how often a missing socket is looked for again
	ctrWorkers         = 4               // concurrent Inspect/Stats calls
	maxPortsPerCtr     = 64
	maxImageLen        = 256
	maxSnapshotBytes   = 240 << 10 // the hub accepts 256 KiB
)

type containerPort struct {
	IP      string `json:"ip"`
	Private int    `json:"private"`
	Public  int    `json:"public"`
	Proto   string `json:"proto"`
}

type containerInfo struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Image     string          `json:"image"`
	State     string          `json:"state"`
	Health    string          `json:"health"`
	CreatedAt int64           `json:"created_at"` // Unix milliseconds
	Ports     []containerPort `json:"ports"`
	Restarts  int             `json:"restarts"`
}

type containersSnapshot struct {
	Total      int             `json:"total"`
	Truncated  bool            `json:"truncated"`
	Containers []containerInfo `json:"containers"`
}

// ctrPrev is the previous reading of one container: the counters for rates
// and the last good Inspect result, kept so a transient Inspect error does
// not make the snapshot flap.
type ctrPrev struct {
	cpu, rx, tx uint64
	hasNet      bool
	hasCounters bool
	at          time.Time

	hasInspect bool
	restarts   int
	health     string
	oomKilled  bool // of the last run, for container.crashed
	exitCode   int
	finishedAt time.Time

	restartLog restartHistory // for container.restarts_recent
}

type containersCollector struct {
	deepBase
	ref      refresher
	probeRef refresher // gates (re-)probing of the daemon socket
	cache    sampleCache
	started  time.Time // the collector's first Collect, the anchor of container.crashed

	detect sync.Once
	cli    *dockerapi.Client // nil when the host string is invalid
	usable atomic.Bool       // the socket exists and may be opened (or the host is TCP)
	denied atomic.Bool       // the daemon refused us: unsupported until restart

	prev map[string]ctrPrev // only touched by refresh, which never runs concurrently
}

func newContainers() *containersCollector {
	return &containersCollector{
		ref:      refresher{interval: containersInterval},
		probeRef: refresher{interval: containersProbe},
	}
}

func (c *containersCollector) Name() string { return "containers" }

// probe checks whether the daemon socket exists and may be opened. A missing
// socket is not final (dockerd may start later or be restarting): the probe
// runs again after containersProbe. Only a permission error is terminal,
// because access is opt-in at install time (D1) and will not change while
// the process runs. An existing socket with a temporarily unreachable daemon
// counts as usable.
func (c *containersCollector) probe(context.Context) {
	if c.cli == nil || c.denied.Load() {
		return
	}
	if p := c.cli.SocketPath(); p != "" {
		if _, err := os.Stat(p); err != nil {
			if isDenied(err) {
				c.denied.Store(true)
			}
			return
		}
		conn, err := net.DialTimeout("unix", p, 2*time.Second)
		if err == nil {
			conn.Close()
		} else if isDenied(err) {
			c.denied.Store(true)
			return
		}
	}
	c.usable.Store(true)
}

// init creates the client and runs the first probe synchronously, so that the
// capability list sent in Hello reflects the socket as it is at start-up. If
// the socket shows up later, Collect starts working by itself; the extended
// capability list is sent to the hub on the next (re)connect.
func (c *containersCollector) init() {
	c.detect.Do(func() {
		o := c.opts()
		cli, err := dockerapi.New(o.DockerHost)
		if err != nil {
			c.denied.Store(true) // misconfigured host: nothing to retry
			return
		}
		c.cli = cli
		c.probeRef.kick(o.Clock, true, c.probe)
	})
}

// isDenied reports whether err means the process may not talk to the daemon.
func isDenied(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}

func (c *containersCollector) ok() bool {
	c.init()
	return c.usable.Load() && !c.denied.Load()
}

func (c *containersCollector) Unsupported() []string {
	if !c.ok() {
		return containersMetrics
	}
	return nil
}

func (c *containersCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	o := c.opts()
	if !c.ok() {
		if !c.denied.Load() {
			c.probeRef.kick(o.Clock, o.Inline, c.probe)
		}
		if !c.ok() {
			return out, nil
		}
	}
	c.ref.kick(o.Clock, o.Inline, c.refresh)
	return c.cache.appendTo(out), nil
}

func (c *containersCollector) SnapshotKind() string { return capability.KindContainers }
func (c *containersCollector) SnapshotSupported() bool {
	return c.ok()
}
func (c *containersCollector) Snapshot() []byte { return c.cache.snapshot() }

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func containerName(s dockerapi.Summary) string {
	if len(s.Names) > 0 {
		return strings.TrimPrefix(s.Names[0], "/")
	}
	return shortID(s.ID)
}

func containerPorts(in []dockerapi.Port) []containerPort {
	out := make([]containerPort, 0, len(in))
	for _, p := range in {
		out = append(out, containerPort{IP: clipString(p.IP, 64), Private: p.PrivatePort, Public: p.PublicPort, Proto: clipString(p.Type, 16)})
	}
	// The daemon does not guarantee an order; sort so the snapshot is stable.
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Private != b.Private {
			return a.Private < b.Private
		}
		if a.Proto != b.Proto {
			return a.Proto < b.Proto
		}
		if a.IP != b.IP {
			return a.IP < b.IP
		}
		return a.Public < b.Public
	})
	if len(out) > maxPortsPerCtr {
		out = out[:maxPortsPerCtr]
	}
	return out
}

// clipString cuts s to n runes.
func clipString(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// ctrDetail is what the worker pool gathers for one container.
type ctrDetail struct {
	done bool // false: skipped because the refresh budget ran out
	ins  *dockerapi.Inspect
	st   *dockerapi.Stats
}

// gather fetches Inspect and Stats for every container with a small worker
// pool. Workers only fill their own slot of the result slice; everything that
// touches shared state happens afterwards on the caller's goroutine.
func gather(ctx context.Context, cli *dockerapi.Client, list []dockerapi.Summary) []ctrDetail {
	res := make([]ctrDetail, len(list))
	idx := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < ctrWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range idx {
				if ctx.Err() != nil {
					continue
				}
				d := ctrDetail{done: true}
				if ins, err := cli.Inspect(ctx, list[i].ID); err == nil {
					d.ins = ins
				}
				if list[i].State == "running" {
					if st, err := cli.Stats(ctx, list[i].ID); err == nil {
						d.st = st
					}
				}
				res[i] = d
			}
		}()
	}
	for i := range list {
		if ctx.Err() != nil {
			break
		}
		idx <- i
	}
	close(idx)
	wg.Wait()
	return res
}

func (c *containersCollector) refresh(ctx context.Context) {
	cli := c.cli
	now := c.opts().Clock.Now()
	if c.started.IsZero() {
		c.started = now
	}

	list, err := cli.List(ctx)
	if err != nil {
		if isDenied(err) {
			c.denied.Store(true)
			c.cache.kill()
			return
		}
		// Daemon unreachable: drop the samples (the series go stale) but keep
		// the last snapshot; retry on the next interval.
		c.cache.set(nil, c.cache.snapshot())
		return
	}
	sort.Slice(list, func(i, j int) bool { return containerName(list[i]) < containerName(list[j]) })
	total := len(list)
	truncated := false
	if len(list) > maxContainers {
		list = list[:maxContainers]
		truncated = true
	}
	details := gather(ctx, cli, list)

	var samples []Sample
	infos := make([]containerInfo, 0, len(list))
	next := make(map[string]ctrPrev, len(list))
	for i, s := range list {
		name := clipLabel(containerName(s))
		add := func(metric string, v float64) {
			samples = append(samples, Sample{Metric: metric, Label: name, Value: v})
		}
		info := containerInfo{
			ID: shortID(s.ID), Name: name, Image: clipString(s.Image, maxImageLen), State: clipString(s.State, 32),
			CreatedAt: s.Created * 1000, Ports: containerPorts(s.Ports),
		}
		d := details[i]
		old, hadOld := c.prev[s.ID]
		cur := old // keeps the last good Inspect (and counters if this pass got none)
		running := s.State == "running"
		if running {
			add(metrics.ContainerState, 1)
		} else {
			add(metrics.ContainerState, 0)
		}
		if d.ins != nil {
			cur.hasInspect, cur.restarts, cur.health = true, d.ins.RestartCount, ""
			if h := d.ins.State.Health; h != nil && h.Status != "none" {
				cur.health = clipString(h.Status, 32)
			}
			cur.oomKilled, cur.exitCode = d.ins.State.OOMKilled, d.ins.State.ExitCode
			cur.finishedAt = d.ins.FinishedTime()
		}
		if cur.hasInspect {
			info.Restarts, info.Health = cur.restarts, cur.health
			add(metrics.ContainerRestarts, float64(cur.restarts))
			// The alert metrics (phase 6 spec 2.1) need the Inspect data too.
			var recent int
			if len(cur.restartLog) == 0 {
				cur.restartLog = newRestartHistory(now, time.Unix(s.Created, 0))
			}
			cur.restartLog, recent = cur.restartLog.observe(now, cur.restarts)
			add(metrics.ContainerRestartsRecent, float64(recent))
			add(metrics.ContainerCrashed, containerCrashedValue(s.State, cur.oomKilled, cur.exitCode, cur.finishedAt, c.started))
			health := cur.health
			if health == "" {
				health = "none"
			}
			if v, ok := containerHealthValue(s.State, health); ok {
				add(metrics.ContainerHealth, v)
			}
		}
		if d.st != nil {
			st := d.st
			add(metrics.ContainerMem, float64(st.MemUsed()))
			add(metrics.ContainerMemLimit, float64(st.MemLimit()))
			rx, tx, hasNet := st.NetTotals()
			cur.cpu, cur.rx, cur.tx, cur.hasNet, cur.hasCounters, cur.at = st.CPUTotal(), rx, tx, hasNet, true, now
			if hadOld && old.hasCounters {
				if dt := now.Sub(old.at).Seconds(); dt > 0 {
					if cur.cpu >= old.cpu {
						add(metrics.ContainerCPU, float64(cur.cpu-old.cpu)/1e9/dt*100)
					}
					if hasNet && old.hasNet && cur.rx >= old.rx && cur.tx >= old.tx {
						add(metrics.ContainerRxBps, float64(cur.rx-old.rx)/dt)
						add(metrics.ContainerTxBps, float64(cur.tx-old.tx)/dt)
					}
				}
			}
		} else if d.done || !running {
			cur.hasCounters = false // a gap in the counters: no rate over it
		}
		next[s.ID] = cur
		infos = append(infos, info)
	}
	c.prev = next

	// Keep the snapshot below the hub's frame limit.
	snap := containersSnapshot{Total: total, Truncated: truncated, Containers: []containerInfo{}}
	size := 128
	for _, in := range infos {
		b, err := json.Marshal(in)
		if err != nil {
			return
		}
		if size += len(b) + 1; size > maxSnapshotBytes {
			snap.Truncated = true
			break
		}
		snap.Containers = append(snap.Containers, in)
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return
	}
	c.cache.set(samples, b)
}
