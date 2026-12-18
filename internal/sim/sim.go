// Package sim simulates a fleet of agents for load tests. It speaks the real
// agent protocol but invents its metric values.
package sim

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	dialParallel = 32 // concurrent handshakes during Dial
	maxDisks     = 26 // device names sda..sdz
)

type Options struct {
	URL         string // agent endpoint, see AgentURL
	Agents      int
	EnrollToken string
	Cores       int // default 4
	Disks       int // default 2
	NICs        int // default 2
	Seed        int64
	// Names are the host names of the first len(Names) agents (for demos and
	// screenshots); the others are sim-0000, sim-0001 and so on.
	Names []string
	// Platform is the platform the agents report, default "simulator".
	Platform string
}

// hostName is the host name agent idx reports.
func (o *Options) hostName(idx int) string {
	if idx < len(o.Names) && o.Names[idx] != "" {
		return o.Names[idx]
	}
	return fmt.Sprintf("sim-%04d", idx)
}

type Stats struct {
	Agents    int
	Connected int
	Reports   uint64
	Samples   uint64
}

// Fleet is a set of connected simulated agents.
type Fleet struct {
	o      Options
	agents []*agent
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	reports atomic.Uint64
	samples atomic.Uint64

	mu  sync.Mutex
	err error
}

type agent struct {
	idx      int
	conn     *websocket.Conn
	deviceID int64
	down     atomic.Bool

	// Value generator state; used by Report only.
	rng     *rand.Rand
	cpu     float64
	mem     float64 // used fraction of memory, a slow random walk
	disk    float64 // used fraction of the first disk
	uptime  float64 // seconds at the first report
	rounds  int
	rxTotal []float64
	txTotal []float64
}

// AgentURL turns a hub base URL into the agent WebSocket endpoint.
func AgentURL(hub string) string {
	u := strings.TrimRight(hub, "/")
	switch {
	case strings.HasPrefix(u, "https://"):
		u = "wss://" + strings.TrimPrefix(u, "https://")
	case strings.HasPrefix(u, "http://"):
		u = "ws://" + strings.TrimPrefix(u, "http://")
	}
	return u + "/ws/agent"
}

func (o *Options) normalize() error {
	if o.Cores == 0 {
		o.Cores = 4
	}
	if o.Disks == 0 {
		o.Disks = 2
	}
	if o.NICs == 0 {
		o.NICs = 2
	}
	if o.Platform == "" {
		o.Platform = "simulator"
	}
	switch {
	case o.URL == "":
		return errors.New("sim: URL is required")
	case o.Agents < 1:
		return errors.New("sim: Agents must be at least 1")
	case o.EnrollToken == "":
		return errors.New("sim: EnrollToken is required")
	case o.Cores < 1 || o.Cores > metrics.MaxCPUCores:
		return fmt.Errorf("sim: Cores must be 1-%d", metrics.MaxCPUCores)
	case o.Disks < 1 || o.Disks > maxDisks:
		return fmt.Errorf("sim: Disks must be 1-%d", maxDisks)
	case o.NICs < 1:
		return errors.New("sim: NICs must be at least 1")
	}
	return nil
}

// Dial connects all agents. Each one enrolls with the shared enroll token
// and its own fingerprint, waits for Welcome and Config, and sends its
// Hardware and NetInfo. If any agent fails, the others are closed and the
// first error is returned.
func Dial(ctx context.Context, o Options) (*Fleet, error) {
	if err := o.normalize(); err != nil {
		return nil, err
	}
	f := &Fleet{o: o, agents: make([]*agent, o.Agents)}
	f.ctx, f.cancel = context.WithCancel(context.Background())

	var (
		wg       sync.WaitGroup
		sem      = make(chan struct{}, dialParallel)
		errMu    sync.Mutex
		firstErr error
	)
	for i := 0; i < o.Agents; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			a, err := f.dialOne(ctx, i)
			if err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("sim: agent %d: %w", i, err)
				}
				errMu.Unlock()
				return
			}
			f.agents[i] = a
		}()
	}
	wg.Wait()
	if firstErr != nil {
		f.cancel()
		for _, a := range f.agents {
			if a != nil {
				a.conn.CloseNow()
			}
		}
		return nil, firstErr
	}
	for _, a := range f.agents {
		f.wg.Add(1)
		go f.readLoop(a)
	}
	return f, nil
}

func (f *Fleet) dialOne(ctx context.Context, idx int) (*agent, error) {
	o := f.o
	sum := sha256.Sum256([]byte(fmt.Sprintf("ovp-sim-%d-%d", o.Seed, idx)))
	hdr := http.Header{}
	hdr.Set(ovpv1.HeaderEnroll, o.EnrollToken)
	hdr.Set(ovpv1.HeaderFingerprint, hex.EncodeToString(sum[:]))
	conn, _, err := websocket.Dial(ctx, o.URL, &websocket.DialOptions{
		HTTPHeader: hdr, Subprotocols: []string{ovpv1.Subprotocol}})
	if err != nil {
		return nil, err
	}
	a := &agent{
		idx: idx, conn: conn,
		rng:     rand.New(rand.NewSource(o.Seed*1_000_003 + int64(idx))),
		rxTotal: make([]float64, o.NICs),
		txTotal: make([]float64, o.NICs),
	}
	a.cpu = a.rng.Float64() * 60
	a.mem = 0.3 + 0.4*a.rng.Float64()
	a.disk = 0.15 + 0.6*a.rng.Float64()
	a.uptime = float64(86400 * (1 + a.rng.Intn(90)))
	if err := a.handshake(ctx, o); err != nil {
		conn.CloseNow()
		return nil, err
	}
	return a, nil
}

func (a *agent) handshake(ctx context.Context, o Options) error {
	name := o.hostName(a.idx)
	err := a.send(ctx, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hello{Hello: &ovpv1.Hello{
		Protocol: ovpv1.ProtocolVersion, AgentVersion: "0.1.0", InstallType: "binary",
		Hostname: name, Os: "linux", Arch: "amd64", Platform: o.Platform, Kernel: "0.0.0", NameHint: name,
	}}})
	if err != nil {
		return err
	}
	m, err := a.recv(ctx)
	if err != nil {
		return fmt.Errorf("waiting for Welcome: %w", err)
	}
	w := m.GetWelcome()
	if w == nil {
		return errors.New("first hub message is not Welcome")
	}
	a.deviceID = w.GetDeviceId()
	if m, err = a.recv(ctx); err != nil {
		return fmt.Errorf("waiting for Config: %w", err)
	}
	if m.GetConfig() == nil {
		return errors.New("second hub message is not Config")
	}

	hw := fmt.Sprintf(`{"host":{"os":"linux","platform":%q,"platform_version":"1","kernel":"0.0.0","virtualization":"sim"},`+
		`"cpu":{"model":"Simulated CPU","cores":%d,"threads":%d,"mhz":3000},`+
		`"memory":{"total":8589934592,"swap_total":2147483648},"disks":[],"nics":[],`+
		`"board":{"vendor":"sim","product":"sim","bios_version":"0"}}`, o.Platform, o.Cores, o.Cores)
	if err := a.send(ctx, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{Json: []byte(hw)}}}); err != nil {
		return err
	}
	ni := fmt.Sprintf(`{"private_ips":["10.%d.%d.%d"]}`, a.idx>>16&255, a.idx>>8&255, a.idx&255)
	return a.send(ctx, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_NetInfo{NetInfo: &ovpv1.NetInfo{Json: []byte(ni)}}})
}

func (a *agent) send(ctx context.Context, m *ovpv1.AgentMessage) error {
	data, err := proto.Marshal(m)
	if err != nil {
		return err
	}
	return a.conn.Write(ctx, websocket.MessageBinary, data)
}

func (a *agent) recv(ctx context.Context) (*ovpv1.HubMessage, error) {
	_, data, err := a.conn.Read(ctx)
	if err != nil {
		return nil, err
	}
	var m ovpv1.HubMessage
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// readLoop drains hub messages (Config, SetRate, ...) and, as a side effect,
// answers the hub's pings. It ends when the connection does.
func (f *Fleet) readLoop(a *agent) {
	defer f.wg.Done()
	for {
		if _, _, err := a.conn.Read(f.ctx); err != nil {
			a.down.Store(true)
			if f.ctx.Err() == nil {
				f.fail(fmt.Errorf("sim: agent %d (device %d): connection lost: %w", a.idx, a.deviceID, err))
			}
			return
		}
	}
}

func (f *Fleet) fail(err error) {
	f.mu.Lock()
	if f.err == nil {
		f.err = err
	}
	f.mu.Unlock()
}

// Err returns the first connection error since Dial, or nil.
func (f *Fleet) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

// SamplesPerReport is the number of samples (and series) of each agent.
func (f *Fleet) SamplesPerReport() int {
	return 10 + f.o.Cores + 6*f.o.Disks + 4*(f.o.NICs+1)
}

// DeviceIDs returns the device id the hub assigned to each agent.
func (f *Fleet) DeviceIDs() []int64 {
	ids := make([]int64, len(f.agents))
	for i, a := range f.agents {
		ids[i] = a.deviceID
	}
	return ids
}

func (f *Fleet) Stats() Stats {
	s := Stats{Agents: len(f.agents), Reports: f.reports.Load(), Samples: f.samples.Load()}
	for _, a := range f.agents {
		if !a.down.Load() {
			s.Connected++
		}
	}
	return s
}

// Report sends one Report from every agent. It must not be called
// concurrently with itself.
func (f *Fleet) Report(ctx context.Context, collectedAt time.Time) error {
	ms := collectedAt.UnixMilli()
	for _, a := range f.agents {
		// The websocket write may still succeed on a cancelled context when
		// it wins the race for the write lock, so check explicitly.
		if err := ctx.Err(); err != nil {
			return err
		}
		samples := a.nextSamples(f.o)
		err := a.send(ctx, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Report{Report: &ovpv1.Report{
			CollectedAtMs: ms, Samples: samples,
		}}})
		if err != nil {
			err = fmt.Errorf("sim: agent %d (device %d): %w", a.idx, a.deviceID, err)
			if ctx.Err() == nil { // a caller that gave up is not a connection failure
				f.fail(err)
			}
			return err
		}
		f.reports.Add(1)
		f.samples.Add(uint64(len(samples)))
	}
	return nil
}

// Run reports immediately and then once per interval until ctx ends.
func (f *Fleet) Run(ctx context.Context, clk clock.Clock, interval time.Duration) error {
	t := clk.NewTicker(interval)
	defer t.Stop()
	for {
		if err := f.Report(ctx, clk.Now()); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C():
		}
	}
}

// Close drops all connections and waits for the readers to finish.
func (f *Fleet) Close() {
	f.cancel()
	for _, a := range f.agents {
		a.conn.CloseNow()
	}
	f.wg.Wait()
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// nextSamples produces one report's worth of plausible values: CPU is a
// random walk, counters only grow.
func (a *agent) nextSamples(o Options) []*ovpv1.Sample {
	r := a.rng
	out := make([]*ovpv1.Sample, 0, 10+o.Cores+6*o.Disks+4*(o.NICs+1))
	add := func(metric, label string, v float64) {
		out = append(out, &ovpv1.Sample{Metric: metric, Label: label, Value: v})
	}
	a.rounds++

	a.cpu = clampPercent(a.cpu + r.Float64()*10 - 5)
	add(metrics.CPUUsage, "", a.cpu)
	for c := 0; c < o.Cores; c++ {
		add(metrics.CPUCoreUsage, strconv.Itoa(c), clampPercent(a.cpu+r.Float64()*20-10))
	}

	const memTotal, swapTotal = float64(8 << 30), float64(2 << 30)
	a.mem = clampFraction(a.mem+r.Float64()*0.02-0.01, 0.1, 0.95)
	memUsed := memTotal * a.mem
	add(metrics.MemUsed, "", memUsed)
	add(metrics.MemTotal, "", memTotal)
	add(metrics.MemUsage, "", memUsed/memTotal*100)
	add(metrics.SwapUsed, "", swapTotal*0.1*r.Float64())
	add(metrics.SwapTotal, "", swapTotal)
	load := a.cpu / 100 * float64(o.Cores)
	add(metrics.Load1, "", load)
	add(metrics.Load5, "", load*0.9)
	add(metrics.Load15, "", load*0.8)
	add(metrics.Uptime, "", a.uptime+float64(a.rounds))

	for d := 0; d < o.Disks; d++ {
		mount := "/"
		if d > 0 {
			mount = "/data" + strconv.Itoa(d)
		}
		const total = float64(512 << 30)
		used := total * clampFraction(a.disk*(1-0.3*float64(d))+0.00001*float64(a.rounds), 0.01, 0.99)
		add(metrics.DiskUsed, mount, used)
		add(metrics.DiskTotal, mount, total)
		add(metrics.DiskUsage, mount, used/total*100)
		dev := "sd" + string(rune('a'+d))
		add(metrics.DiskIOReadBPS, dev, r.Float64()*5e6)
		add(metrics.DiskIOWriteBPS, dev, r.Float64()*5e6)
		add(metrics.DiskIOBusy, dev, r.Float64()*100)
	}

	var rxSum, txSum, rxAll, txAll float64
	for n := 0; n < o.NICs; n++ {
		name := "eth" + strconv.Itoa(n)
		rx, tx := r.Float64()*1e7, r.Float64()*1e6
		a.rxTotal[n] += rx
		a.txTotal[n] += tx
		add(metrics.NetRxBPS, name, rx)
		add(metrics.NetTxBPS, name, tx)
		add(metrics.NetRxTotal, name, a.rxTotal[n])
		add(metrics.NetTxTotal, name, a.txTotal[n])
		rxSum, txSum = rxSum+rx, txSum+tx
		rxAll, txAll = rxAll+a.rxTotal[n], txAll+a.txTotal[n]
	}
	add(metrics.NetRxBPS, "", rxSum)
	add(metrics.NetTxBPS, "", txSum)
	add(metrics.NetRxTotal, "", rxAll)
	add(metrics.NetTxTotal, "", txAll)
	return out
}

func clampFraction(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}
