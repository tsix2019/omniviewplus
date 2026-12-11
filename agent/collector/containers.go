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

// ctrPrev is the previous counter reading of one container.
type ctrPrev struct {
	cpu, rx, tx uint64
	hasNet      bool
	at          time.Time
}

type containersCollector struct {
	deepBase
	ref   refresher
	cache sampleCache

	detect sync.Once
	cli    *dockerapi.Client
	usable bool
	denied atomic.Bool // the daemon refused us after start-up: unsupported until restart

	prev map[string]ctrPrev // only touched by refresh, which never runs concurrently
}

func newContainers() *containersCollector {
	return &containersCollector{ref: refresher{interval: containersInterval}}
}

func (c *containersCollector) Name() string { return "containers" }

// client decides once whether a container runtime is present: a missing
// socket file means "unsupported until restart"; an existing socket with a
// temporarily unreachable daemon stays supported.
func (c *containersCollector) client() (*dockerapi.Client, bool) {
	c.detect.Do(func() {
		cli, err := dockerapi.New(c.opts().DockerHost)
		if err != nil {
			return
		}
		if p := cli.SocketPath(); p != "" {
			if _, err := os.Stat(p); err != nil {
				return
			}
			// Opt-in access (see D1): a socket the service user may not
			// open is "unsupported", quietly and until restart.
			if conn, err := net.DialTimeout("unix", p, 2*time.Second); err == nil {
				conn.Close()
			} else if isDenied(err) {
				return
			}
		}
		c.cli, c.usable = cli, true
	})
	return c.cli, c.usable
}

// isDenied reports whether err means the process may not talk to the daemon.
func isDenied(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM)
}

// usableClient is client() minus a daemon that refused us after start-up.
func (c *containersCollector) usableClient() (*dockerapi.Client, bool) {
	cli, ok := c.client()
	if ok && c.denied.Load() {
		return nil, false
	}
	return cli, ok
}

func (c *containersCollector) Unsupported() []string {
	if _, ok := c.usableClient(); !ok {
		return containersMetrics
	}
	return nil
}

func (c *containersCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	if _, ok := c.usableClient(); !ok {
		return out, nil
	}
	o := c.opts()
	c.ref.kick(o.Clock, o.Inline, c.refresh)
	return c.cache.appendTo(out), nil
}

func (c *containersCollector) SnapshotKind() string { return capability.KindContainers }
func (c *containersCollector) SnapshotSupported() bool {
	_, ok := c.usableClient()
	return ok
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
		out = append(out, containerPort{IP: p.IP, Private: p.PrivatePort, Public: p.PublicPort, Proto: p.Type})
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
	return out
}

func (c *containersCollector) refresh(ctx context.Context) {
	cli, _ := c.client()
	now := c.opts().Clock.Now()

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
	snap := containersSnapshot{Total: len(list), Containers: []containerInfo{}}
	if len(list) > maxContainers {
		list = list[:maxContainers]
		snap.Truncated = true
	}

	var samples []Sample
	next := make(map[string]ctrPrev, len(list))
	for _, s := range list {
		name := clipLabel(containerName(s))
		add := func(metric string, v float64) {
			samples = append(samples, Sample{Metric: metric, Label: name, Value: v})
		}
		info := containerInfo{
			ID: shortID(s.ID), Name: name, Image: s.Image, State: s.State,
			CreatedAt: s.Created * 1000, Ports: containerPorts(s.Ports),
		}
		running := s.State == "running"
		if running {
			add(metrics.ContainerState, 1)
		} else {
			add(metrics.ContainerState, 0)
		}
		if ins, err := cli.Inspect(ctx, s.ID); err == nil {
			info.Restarts = ins.RestartCount
			if h := ins.State.Health; h != nil && h.Status != "none" {
				info.Health = h.Status
			}
			add(metrics.ContainerRestarts, float64(ins.RestartCount))
		}
		if running {
			if st, err := cli.Stats(ctx, s.ID); err == nil {
				add(metrics.ContainerMem, float64(st.MemUsed()))
				add(metrics.ContainerMemLimit, float64(st.MemLimit()))
				rx, tx, hasNet := st.NetTotals()
				cur := ctrPrev{cpu: st.CPUTotal(), rx: rx, tx: tx, hasNet: hasNet, at: now}
				if p, ok := c.prev[s.ID]; ok {
					if dt := now.Sub(p.at).Seconds(); dt > 0 {
						if cur.cpu >= p.cpu {
							add(metrics.ContainerCPU, float64(cur.cpu-p.cpu)/1e9/dt*100)
						}
						if hasNet && p.hasNet && cur.rx >= p.rx && cur.tx >= p.tx {
							add(metrics.ContainerRxBps, float64(cur.rx-p.rx)/dt)
							add(metrics.ContainerTxBps, float64(cur.tx-p.tx)/dt)
						}
					}
				}
				next[s.ID] = cur
			}
		}
		snap.Containers = append(snap.Containers, info)
	}
	c.prev = next

	b, err := json.Marshal(snap)
	if err != nil {
		return
	}
	c.cache.set(samples, b)
}
