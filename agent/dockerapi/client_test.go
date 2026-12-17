package dockerapi_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/dockerapi"
	"github.com/tsix2019/omniviewplus/agent/dockerapi/dockertest"
)

func web() *dockertest.Container {
	return &dockertest.Container{
		ID: "8dfafdbc3a40aabbccddeeff00112233445566778899aabbccddeeff0011223344", Name: "web", Image: "nginx:1.27",
		State: "running", Health: "healthy", Created: 1789000000, RestartCount: 2,
		Ports:    []dockerapi.Port{{IP: "0.0.0.0", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}, {PrivatePort: 443, Type: "tcp"}},
		CPUTotal: 100_000_000_000, MemUsage: 52428800, MemInactiveFile: 10485760, MemLimit: 2147483648,
		Rx: 5000, Tx: 7000,
		Logs: []dockertest.LogFrame{{Stream: 1, Data: "hello\n"}, {Stream: 2, Data: "oops\n"}, {Stream: 1, Data: "world\n"}},
	}
}

func client(t *testing.T, f *dockertest.Fake) *dockerapi.Client {
	t.Helper()
	c, err := dockerapi.New(f.Host())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Phase 6: Inspect carries how the last run ended, for container.crashed.
func TestInspectExitState(t *testing.T) {
	f := dockertest.New(
		&dockertest.Container{ID: "1111", Name: "oom", Image: "busybox", State: "exited", ExitCode: 137, OOMKilled: true, FinishedAt: time.Date(2026, 5, 1, 12, 30, 0, 123456789, time.UTC)},
		&dockertest.Container{ID: "2222", Name: "fail", Image: "busybox", State: "exited", ExitCode: 1},
	)
	defer f.Close()
	c, ctx := client(t, f), context.Background()
	ins, err := c.Inspect(ctx, "oom")
	if err != nil || ins.State.ExitCode != 137 || !ins.State.OOMKilled || ins.State.Status != "exited" {
		t.Fatalf("oom: %+v, %v", ins, err)
	}
	if got := ins.FinishedTime(); !got.Equal(time.Date(2026, 5, 1, 12, 30, 0, 123456789, time.UTC)) {
		t.Fatalf("oom FinishedTime = %v", got)
	}
	ins, err = c.Inspect(ctx, "fail")
	if err != nil || ins.State.ExitCode != 1 || ins.State.OOMKilled {
		t.Fatalf("fail: %+v, %v", ins, err)
	}
	if !ins.FinishedTime().IsZero() {
		t.Fatalf("fail FinishedTime = %v, want zero (never)", ins.FinishedTime())
	}
}

func TestListInspectStats(t *testing.T) {
	f := dockertest.New(web(), &dockertest.Container{ID: "1111", Name: "db", Image: "postgres:17", State: "exited", NoNetwork: true})
	defer f.Close()
	c, ctx := client(t, f), context.Background()

	if err := c.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	list, err := c.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("List = %v, %v (stopped containers must be included)", list, err)
	}
	s := list[0]
	if s.ID != web().ID || s.Names[0] != "/web" || s.Image != "nginx:1.27" || s.State != "running" || s.Created != 1789000000 {
		t.Fatalf("summary = %+v", s)
	}
	if len(s.Ports) != 2 || s.Ports[0] != (dockerapi.Port{IP: "0.0.0.0", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}) ||
		s.Ports[1] != (dockerapi.Port{PrivatePort: 443, Type: "tcp"}) {
		t.Fatalf("ports = %+v", s.Ports)
	}

	ins, err := c.Inspect(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if ins.RestartCount != 2 || ins.State.Status != "running" || ins.State.Health == nil || ins.State.Health.Status != "healthy" || ins.Config.Tty {
		t.Fatalf("inspect = %+v", ins)
	}
	if ins, _ := c.Inspect(ctx, "db"); ins == nil || ins.State.Health != nil {
		t.Fatalf("a container without health check must have nil Health: %+v", ins)
	}

	st, err := c.Stats(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.CPUTotal() != 100_000_000_000 || st.MemUsed() != 52428800-10485760 || st.MemLimit() != 2147483648 {
		t.Fatalf("stats cpu=%d mem=%d limit=%d", st.CPUTotal(), st.MemUsed(), st.MemLimit())
	}
	if rx, tx, ok := st.NetTotals(); !ok || rx != 5000 || tx != 7000 {
		t.Fatalf("net = %d %d %v", rx, tx, ok)
	}
	st, _ = c.Stats(ctx, "db")
	if _, _, ok := st.NetTotals(); ok {
		t.Fatal("host-network container must report ok=false")
	}
}

func TestNotFound(t *testing.T) {
	f := dockertest.New()
	defer f.Close()
	c := client(t, f)
	if _, err := c.Inspect(context.Background(), "nope"); !errors.Is(err, dockerapi.ErrNotFound) {
		t.Fatalf("Inspect err = %v", err)
	}
	if _, err := c.Logs(context.Background(), "nope", 10, false); !errors.Is(err, dockerapi.ErrNotFound) {
		t.Fatalf("Logs err = %v", err)
	}
}

func TestLogsDemuxAndTail(t *testing.T) {
	f := dockertest.New(web())
	defer f.Close()
	c := client(t, f)
	rc, err := c.Logs(context.Background(), "web", 100, false)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if string(got) != "hello\noops\nworld\n" {
		t.Fatalf("logs = %q", got)
	}
	rc, _ = c.Logs(context.Background(), "web", 1, false)
	got, _ = io.ReadAll(rc)
	rc.Close()
	if string(got) != "world\n" {
		t.Fatalf("tail=1 logs = %q", got)
	}
}

func TestLogsTTYIsRaw(t *testing.T) {
	tty := web()
	tty.TTY = true
	f := dockertest.New(tty)
	defer f.Close()
	rc, err := client(t, f).Logs(context.Background(), "web", 100, false)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if string(got) != "hello\noops\nworld\n" {
		t.Fatalf("logs = %q", got)
	}
}

func waitName(t *testing.T, ch <-chan string) string {
	t.Helper()
	select {
	case s := <-ch:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the fake daemon")
		return ""
	}
}

func TestLogsFollowStopsOnCancel(t *testing.T) {
	f := dockertest.New(web())
	defer f.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rc, err := client(t, f).Logs(ctx, "web", 1, true)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	buf := make([]byte, 64)
	if _, err := io.ReadFull(rc, buf[:6]); err != nil || string(buf[:6]) != "world\n" {
		t.Fatalf("first read = %q, %v", buf[:6], err)
	}
	waitName(t, f.FollowStarted)
	f.Push("web", dockertest.LogFrame{Stream: 2, Data: "live\n"})
	if _, err := io.ReadFull(rc, buf[:5]); err != nil || string(buf[:5]) != "live\n" {
		t.Fatalf("live read = %q, %v", buf[:5], err)
	}
	cancel()
	if got := waitName(t, f.FollowEnded); got != "web" {
		t.Fatalf("follow ended for %q", got)
	}
	if _, err := rc.Read(buf); err == nil {
		t.Fatal("Read must fail after cancellation")
	}
}

func TestUnixSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets are exercised on unix-like systems only")
	}
	dir, err := os.MkdirTemp("", "ovp")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "docker.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	f := dockertest.New(web())
	defer f.Close()
	srv := &http.Server{Handler: f.Handler()}
	go srv.Serve(l)
	defer srv.Close()

	c, err := dockerapi.New("unix://" + sock)
	if err != nil {
		t.Fatal(err)
	}
	if c.SocketPath() != sock {
		t.Fatalf("SocketPath = %q", c.SocketPath())
	}
	if list, err := c.List(context.Background()); err != nil || len(list) != 1 {
		t.Fatalf("List over unix socket = %v, %v", list, err)
	}
}

func TestNewRejectsUnknownScheme(t *testing.T) {
	for _, h := range []string{"", "ssh://host", "unix://", "/var/run/docker.sock"} {
		if _, err := dockerapi.New(h); err == nil {
			t.Errorf("New(%q) accepted", h)
		}
	}
	if c, err := dockerapi.New("tcp://127.0.0.1:2375"); err != nil || c.SocketPath() != "" {
		t.Errorf("tcp host: %v", err)
	}
}

func TestRedirectsAreRefused(t *testing.T) {
	var hits int
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write([]byte("[]"))
	}))
	defer target.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/containers/json", http.StatusFound)
	}))
	defer redir.Close()
	c, err := dockerapi.New(redir.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.List(context.Background()); err == nil {
		t.Fatal("List followed a redirect")
	}
	if hits != 0 {
		t.Fatalf("redirect target was contacted %d times", hits)
	}
}

func TestOversizedJSONIsRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"Image":"`))
		chunk := bytes.Repeat([]byte("a"), 1<<20)
		for i := 0; i < 10; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
		w.Write([]byte(`"}]`))
	}))
	defer srv.Close()
	c, _ := dockerapi.New(srv.URL)
	if _, err := c.List(context.Background()); err == nil {
		t.Fatal("a response beyond the size bound must fail")
	}
}

func TestBadNamesAreRefused(t *testing.T) {
	f := dockertest.New(web())
	defer f.Close()
	c := client(t, f)
	ctx := context.Background()
	for _, n := range []string{"", ".", ".."} {
		if _, err := c.Inspect(ctx, n); !errors.Is(err, dockerapi.ErrBadName) {
			t.Errorf("Inspect(%q) = %v", n, err)
		}
		if _, err := c.Stats(ctx, n); !errors.Is(err, dockerapi.ErrBadName) {
			t.Errorf("Stats(%q) = %v", n, err)
		}
		if _, err := c.Logs(ctx, n, 1, false); !errors.Is(err, dockerapi.ErrBadName) {
			t.Errorf("Logs(%q) = %v", n, err)
		}
	}
	if f.Requests("/") != 0 {
		t.Errorf("bad names reached the daemon (%d requests)", f.Requests("/"))
	}
}

func TestTooLargeIsClearError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.Repeat([]byte(" "), 9<<20))
	}))
	defer srv.Close()
	c, _ := dockerapi.New(srv.URL)
	if _, err := c.List(context.Background()); !errors.Is(err, dockerapi.ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

func TestTCPHostTrailingSlash(t *testing.T) {
	f := dockertest.New(web())
	defer f.Close()
	c, err := dockerapi.New(f.Host() + "/")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("Ping with trailing slash: %v", err)
	}
}
