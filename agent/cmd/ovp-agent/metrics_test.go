package main

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/promtext"
)

// A metrics_listen address that cannot be bound stops the agent with exit
// code 2 instead of being ignored.
func TestServeFailsWhenMetricsListenIsTaken(t *testing.T) {
	resetDeep(t)
	_, errOut := capture(t)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	cfg := &config.Config{
		Hub: "https://mon.example.com", Token: "ovp_dev_x", StateDir: t.TempDir(),
		Collectors: "all", ProbeAllow: "local", LogLevel: "warn", MetricsListen: taken.Addr().String(),
	}
	if code := serve(context.Background(), cfg, clock.Real(), func(int) {}); code != 2 {
		t.Errorf("exit code %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "metrics_listen") {
		t.Errorf("the error should name metrics_listen: %q", errOut)
	}
}

func TestServeExportsTheLatestCollection(t *testing.T) {
	resetDeep(t)
	capture(t)
	hub := newMiniHub(t, "ovp_dev_issued")
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := free.Addr().String()
	free.Close()
	cfg := &config.Config{
		Hub: hub.srv.URL, EnrollToken: "ovp_enr_test", StateDir: t.TempDir(),
		Collectors: "all", ProbeAllow: "local", LogLevel: "warn", MetricsListen: addr,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- serve(ctx, cfg, clock.Real(), func(int) {}) }()

	// The exporter is updated before the report is sent.
	wait(t, hub.reports, "the first Report")
	resp, err := http.Get("http://" + addr + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	fams, err := promtext.Parse(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != promtext.ContentType {
		t.Fatalf("GET /metrics: %d %q %v", resp.StatusCode, resp.Header.Get("Content-Type"), err)
	}
	found := false
	for _, f := range fams {
		found = found || f.Name == "ovp_mem_total" && len(f.Samples) == 1 && f.Samples[0].TS > 0
	}
	if !found {
		t.Errorf("no ovp_mem_total sample with a timestamp in %d families", len(fams))
	}

	// DNS rebinding: a request naming another host is refused.
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(c, "GET /metrics HTTP/1.1\r\nHost: rebind.example:"+addr[strings.LastIndex(addr, ":")+1:]+"\r\n\r\n")
	r, err := http.ReadResponse(bufio.NewReader(c), nil)
	c.Close()
	if err != nil || r.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Host: %v %v", r, err)
	}

	cancel()
	if code := wait(t, done, "serve to return"); code != 0 {
		t.Errorf("exit code %d", code)
	}
	// serve waits for the endpoint: the port is closed once it has returned.
	if c, err := net.Dial("tcp", addr); err == nil {
		c.Close()
		t.Error("the /metrics port is still open after serve returned")
	}
}
