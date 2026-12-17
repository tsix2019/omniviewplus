package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/dockerapi"
	"github.com/tsix2019/omniviewplus/agent/dockerapi/dockertest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

func fakeWeb() *dockertest.Container {
	return &dockertest.Container{
		ID: "8dfafdbc3a40aabbccddeeff00112233445566778899aabbccddeeff0011223344", Name: "web", Image: "nginx:1.27",
		State: "running", Health: "healthy", Created: 1789000000, RestartCount: 2,
		Ports:    []dockerapi.Port{{IP: "0.0.0.0", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}},
		CPUTotal: 100_000_000_000, MemUsage: 52428800, MemInactiveFile: 10485760, MemLimit: 2147483648,
		Rx: 5000, Tx: 7000,
	}
}

func newTestContainers(host string, clk clock.Clock) *containersCollector {
	c := newContainers()
	c.preset = &DeepOptions{Clock: clk, DockerHost: host, Inline: true}
	return c
}

func TestContainersCollector(t *testing.T) {
	f := dockertest.New(fakeWeb(), &dockertest.Container{ID: "1111222233334444", Name: "db", Image: "postgres:17", State: "exited", Created: 1788000000})
	defer f.Close()
	clk := testClock()
	c := newTestContainers(f.Host(), clk)
	ctx := context.Background()

	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	out, err := c.Collect(ctx, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	first := map[string]float64{
		metrics.ContainerState: 1, metrics.ContainerRestarts: 2,
		metrics.ContainerMem: 52428800 - 10485760, metrics.ContainerMemLimit: 2147483648,
	}
	for m, w := range first {
		if got := sampleValue(t, out, m, "web"); got != w {
			t.Errorf("%s = %v, want %v", m, got, w)
		}
	}
	if hasSample(out, metrics.ContainerCPU, "web") || hasSample(out, metrics.ContainerRxBps, "web") {
		t.Error("rates must not be reported on the first sample")
	}
	if got := sampleValue(t, out, metrics.ContainerState, "db"); got != 0 {
		t.Errorf("stopped container state = %v", got)
	}
	if hasSample(out, metrics.ContainerMem, "db") {
		t.Error("a stopped container must not report memory")
	}

	// Phase 6: the alert metrics. web is running and healthy, db exited normally.
	alerts := map[string]float64{
		metrics.ContainerCrashed + "|web": 0, metrics.ContainerHealth + "|web": 1, metrics.ContainerRestartsRecent + "|web": 0,
		metrics.ContainerCrashed + "|db": 0, metrics.ContainerRestartsRecent + "|db": 0,
	}
	for k, w := range alerts {
		m, label, _ := strings.Cut(k, "|")
		if got := sampleValue(t, out, m, label); got != w {
			t.Errorf("%s{%s} = %v, want %v", m, label, got, w)
		}
	}
	if hasSample(out, metrics.ContainerHealth, "db") {
		t.Error("a container without a health check must not report container.health")
	}

	// Collect again within 10 seconds (1-second boost): cache replay, no API calls.
	clk.Advance(time.Second)
	out, _ = c.Collect(ctx, time.Second, nil)
	if n := f.Requests("/containers/json"); n != 1 {
		t.Fatalf("list called %d times within 10s, want 1", n)
	}
	if got := sampleValue(t, out, metrics.ContainerState, "web"); got != 1 {
		t.Errorf("cached state = %v", got)
	}

	// 10 seconds after the first refresh: 5s of CPU time and some traffic.
	f.Update("web", func(w *dockertest.Container) {
		w.CPUTotal += 5_000_000_000
		w.Rx += 10000
		w.Tx += 5000
	})
	clk.Advance(9 * time.Second)
	out, _ = c.Collect(ctx, time.Second, nil)
	if n := f.Requests("/containers/json"); n != 2 {
		t.Fatalf("list called %d times, want 2", n)
	}
	rates := map[string]float64{metrics.ContainerCPU: 50, metrics.ContainerRxBps: 1000, metrics.ContainerTxBps: 500}
	for m, w := range rates {
		if got := sampleValue(t, out, m, "web"); !near(got, w) {
			t.Errorf("%s = %v, want %v", m, got, w)
		}
	}

	var snap containersSnapshot
	if err := json.Unmarshal(c.Snapshot(), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Total != 2 || snap.Truncated || len(snap.Containers) != 2 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.Containers[0].Name != "db" || snap.Containers[0].Health != "" || snap.Containers[0].State != "exited" {
		t.Errorf("containers[0] = %+v (must be sorted by name)", snap.Containers[0])
	}
	want := containerInfo{
		ID: "8dfafdbc3a40", Name: "web", Image: "nginx:1.27", State: "running", Health: "healthy",
		CreatedAt: 1789000000000, Restarts: 2,
		Ports: []containerPort{{IP: "0.0.0.0", Private: 80, Public: 8080, Proto: "tcp"}},
	}
	if !reflect.DeepEqual(snap.Containers[1], want) {
		t.Errorf("containers[1] = %+v", snap.Containers[1])
	}
}

func TestContainersSnapshotIsStable(t *testing.T) {
	f := dockertest.New(fakeWeb())
	defer f.Close()
	clk := testClock()
	c := newTestContainers(f.Host(), clk)
	c.Collect(context.Background(), 0, nil)
	a := string(c.Snapshot())
	f.Update("web", func(w *dockertest.Container) { w.CPUTotal += 1e9; w.MemUsage += 4096 })
	clk.Advance(10 * time.Second)
	c.Collect(context.Background(), 0, nil)
	if b := string(c.Snapshot()); a != b {
		t.Fatalf("snapshot changed although only metrics changed:\n%s\n%s", a, b)
	}
}

func TestContainersTruncatesAt200(t *testing.T) {
	f := dockertest.New()
	defer f.Close()
	for i := 204; i >= 0; i-- {
		f.Add(&dockertest.Container{ID: fmt.Sprintf("%064d", i), Name: fmt.Sprintf("c%03d", i), Image: "busybox", State: "exited"})
	}
	c := newTestContainers(f.Host(), testClock())
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 800 {
		t.Fatalf("samples = %d, want 800 (state, restarts, restarts_recent and crashed for 200 containers)", len(out))
	}
	var snap containersSnapshot
	json.Unmarshal(c.Snapshot(), &snap)
	if snap.Total != 205 || !snap.Truncated || len(snap.Containers) != 200 ||
		snap.Containers[0].Name != "c000" || snap.Containers[199].Name != "c199" {
		t.Fatalf("total=%d truncated=%v len=%d", snap.Total, snap.Truncated, len(snap.Containers))
	}
	if snap.Containers[0].Ports == nil {
		t.Fatal("ports must be [] rather than null")
	}
}

func TestContainersUnsupportedWithoutSocket(t *testing.T) {
	c := newTestContainers("unix:///nonexistent/ovp-test/docker.sock", testClock())
	if u := c.Unsupported(); !reflect.DeepEqual(u, containersMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	if c.SnapshotSupported() {
		t.Fatal("snapshot must be unsupported")
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 || c.Snapshot() != nil {
		t.Fatalf("Collect = %v, %v", out, err)
	}
}

func TestContainersDaemonDownKeepsSupport(t *testing.T) {
	f := dockertest.New(fakeWeb())
	clk := testClock()
	c := newTestContainers(f.Host(), clk)
	c.Collect(context.Background(), 0, nil)
	f.Close() // daemon goes away
	clk.Advance(10 * time.Second)
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 0 {
		t.Fatalf("stale samples while the daemon is down: %v", out)
	}
	if len(c.Unsupported()) != 0 {
		t.Fatal("a temporarily unreachable daemon must not flip to unsupported")
	}
}

func TestIsDenied(t *testing.T) {
	denied := &url.Error{Op: "Get", URL: "http://docker/_ping", Err: &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.EACCES)}}
	if !isDenied(denied) {
		t.Error("EACCES from connect must count as denied")
	}
	if isDenied(&net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}) {
		t.Error("a refused connection is a daemon problem, not a permission problem")
	}
	if isDenied(nil) {
		t.Error("nil is not a denial")
	}
}

func TestContainersDeniedAfterStartIsQuietlyUnsupported(t *testing.T) {
	f := dockertest.New(fakeWeb())
	defer f.Close()
	c := newTestContainers(f.Host(), testClock())
	c.init() // resolve
	c.denied.Store(true)
	if u := c.Unsupported(); !reflect.DeepEqual(u, containersMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 || f.Requests("/") != 0 {
		t.Fatalf("a denied collector must stay silent: %v %v requests=%d", out, err, f.Requests("/"))
	}
}

// unixDaemon serves the fake on a unix socket at path.
func unixDaemon(t *testing.T, f *dockertest.Fake, path string) func() {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: f.Handler()}
	go srv.Serve(l)
	return func() { srv.Close() }
}

func TestContainersSocketAppearingLaterIsPickedUp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets")
	}
	dir, err := os.MkdirTemp("", "ovp")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "docker.sock")
	f := dockertest.New(fakeWeb())
	defer f.Close()
	clk := testClock()
	c := newTestContainers("unix://"+sock, clk)

	if u := c.Unsupported(); !reflect.DeepEqual(u, containersMetrics) {
		t.Fatalf("Unsupported at start = %v, want all", u)
	}
	defer unixDaemon(t, f, sock)()

	// Within 5 minutes the socket is not looked for again.
	clk.Advance(4 * time.Minute)
	if out, _ := c.Collect(context.Background(), 0, nil); len(out) != 0 || c.SnapshotSupported() {
		t.Fatalf("re-probed too early: %v", out)
	}
	clk.Advance(time.Minute)
	out, _ := c.Collect(context.Background(), 0, nil)
	if got := sampleValue(t, out, metrics.ContainerState, "web"); got != 1 {
		t.Fatalf("state after the socket appeared = %v (samples %v)", got, out)
	}
	if !c.SnapshotSupported() || len(c.Unsupported()) != 0 {
		t.Fatal("collector must become supported once the socket is usable")
	}
}

func TestContainersDeniedIsTerminal(t *testing.T) {
	c := newTestContainers("tcp://127.0.0.1:1", testClock())
	c.init()
	c.denied.Store(true)
	clk := c.preset.Clock.(*clock.Fake)
	clk.Advance(time.Hour)
	c.Collect(context.Background(), 0, nil)
	if c.usable.Load() && !c.denied.Load() {
		t.Fatal("denied must stay denied")
	}
	if len(c.Unsupported()) == 0 {
		t.Fatal("denied collector must be unsupported")
	}
}

// flaky wraps the fake so tests can break single endpoints.
type flaky struct {
	h       http.Handler
	failIns atomic.Bool
	onIns   func() // called for every inspect request
}

func (f *flaky) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if strings.HasSuffix(p, "/json") && strings.HasPrefix(p, "/containers/") && p != "/containers/json" {
		if f.onIns != nil {
			f.onIns()
		}
		if f.failIns.Load() {
			http.Error(w, `{"message":"boom"}`, http.StatusInternalServerError)
			return
		}
	}
	f.h.ServeHTTP(w, r)
}

func TestContainersTransientInspectErrorKeepsValues(t *testing.T) {
	f := dockertest.New(fakeWeb())
	defer f.Close()
	fl := &flaky{h: f.Handler()}
	srv := httptest.NewServer(fl)
	defer srv.Close()
	clk := testClock()
	c := newTestContainers("tcp://"+srv.Listener.Addr().String(), clk)
	c.Collect(context.Background(), 0, nil)
	a := c.Snapshot()

	fl.failIns.Store(true)
	clk.Advance(10 * time.Second)
	out, _ := c.Collect(context.Background(), 0, nil)
	if string(c.Snapshot()) != string(a) {
		t.Fatalf("snapshot flapped on a transient Inspect error:\n%s\n%s", a, c.Snapshot())
	}
	if got := sampleValue(t, out, metrics.ContainerRestarts, "web"); got != 2 {
		t.Fatalf("restarts = %v, want the previous value 2", got)
	}
}

func TestContainersBudgetExpiryKeepsGatheredData(t *testing.T) {
	f := dockertest.New()
	defer f.Close()
	for i := 0; i < 12; i++ {
		f.Add(&dockertest.Container{ID: fmt.Sprintf("%064d", i), Name: fmt.Sprintf("c%02d", i), Image: "busybox", State: "exited"})
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var n atomic.Int32
	fl := &flaky{h: f.Handler(), onIns: func() {
		if n.Add(1) == 3 {
			cancel() // the refresh budget "expires" while containers are being inspected
		}
	}}
	srv := httptest.NewServer(fl)
	defer srv.Close()
	c := newTestContainers("tcp://"+srv.Listener.Addr().String(), testClock())
	c.init()
	c.probe(ctx)
	c.refresh(ctx)
	out := c.cache.appendTo(nil)
	states := 0
	for _, s := range out {
		if s.Metric == metrics.ContainerState {
			states++
		}
	}
	var snap containersSnapshot
	if err := json.Unmarshal(c.Snapshot(), &snap); err != nil {
		t.Fatal(err)
	}
	if states != 12 || len(snap.Containers) != 12 {
		t.Fatalf("states=%d containers=%d, want the whole pass kept", states, len(snap.Containers))
	}
}

func TestContainersSnapshotIsBounded(t *testing.T) {
	f := dockertest.New()
	defer f.Close()
	for i := 0; i < 200; i++ {
		var ports []dockerapi.Port
		for p := 0; p < 100; p++ {
			ports = append(ports, dockerapi.Port{IP: "0.0.0.0", PrivatePort: p, PublicPort: 20000 + p, Type: "tcp"})
		}
		f.Add(&dockertest.Container{ID: fmt.Sprintf("%064d", i), Name: fmt.Sprintf("c%03d", i), Image: strings.Repeat("i", 5000), State: "exited", Ports: ports})
	}
	c := newTestContainers(f.Host(), testClock())
	c.Collect(context.Background(), 0, nil)
	b := c.Snapshot()
	if len(b) > 256<<10 {
		t.Fatalf("snapshot is %d bytes", len(b))
	}
	var snap containersSnapshot
	json.Unmarshal(b, &snap)
	if !snap.Truncated || snap.Total != 200 || len(snap.Containers) == 0 || len(snap.Containers) >= 200 {
		t.Fatalf("total=%d truncated=%v len=%d", snap.Total, snap.Truncated, len(snap.Containers))
	}
	if len(snap.Containers[0].Ports) != 64 || len([]rune(snap.Containers[0].Image)) != 256 {
		t.Fatalf("ports=%d image=%d", len(snap.Containers[0].Ports), len(snap.Containers[0].Image))
	}
}
