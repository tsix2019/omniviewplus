package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/metricsexport"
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
	// serve waits for the endpoint, so the port refuses connections once it
	// has returned. macOS runners have occasionally completed one more
	// handshake right after the return, so allow the kernel a moment; a port
	// that stays open is still a failure.
	deadline := time.Now().Add(time.Second)
	for {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			break
		}
		c.Close()
		if time.Now().After(deadline) {
			t.Fatal("the /metrics port is still open a second after serve returned")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// scrape serves e on a loopback port and returns the status and body of
// GET /metrics with the given Host header.
func scrape(t *testing.T, e *metricsexport.Exporter, host string) (int, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- metricsexport.Serve(ctx, ln, e) }()
	defer func() { cancel(); wait(t, done, "the endpoint to stop") }()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(c, "GET /metrics HTTP/1.1\r\nHost: "+host+"\r\n\r\n")
	r, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(body)
}

// With a bind beyond loopback Prometheus scrapes by the machine's name, so
// that name is accepted in Host; on loopback it is not needed.
func TestMetricsExporterAcceptsTheHostnameOnAnExposedBind(t *testing.T) {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		t.Skipf("no hostname: %v", err)
	}
	for _, listen := range []string{":9101", "0.0.0.0:9101"} {
		e := newMetricsExporter(listen, os.Hostname, nil)
		if code, body := scrape(t, e, hostname+":9101"); code != 200 {
			t.Errorf("%s, Host %s: %d %q, want 200", listen, hostname, code, body)
		}
		if code, body := scrape(t, e, "evil.example:9101"); code != 403 || !strings.Contains(body, "Host not allowed") {
			t.Errorf("%s, Host evil.example: %d %q, want 403 with the hint", listen, code, body)
		}
	}
	e := newMetricsExporter("127.0.0.1:9101", func() (string, error) { return "agent1.lan", nil }, nil)
	if code, _ := scrape(t, e, "agent1:9101"); code != 403 {
		t.Errorf("loopback bind accepts the hostname: %d", code)
	}
	e = newMetricsExporter(":9101", func() (string, error) { return "Agent1.Lan", nil }, nil)
	for _, host := range []string{"agent1:9101", "AGENT1.lan.", "127.0.0.1:9101"} {
		if code, _ := scrape(t, e, host); code != 200 {
			t.Errorf("exposed bind, Host %s: %d, want 200", host, code)
		}
	}
	// The configured listen host is accepted too.
	e = newMetricsExporter("metrics.lan:9101", func() (string, error) { return "", errors.New("no name") }, nil)
	if code, _ := scrape(t, e, "metrics.lan:9101"); code != 200 {
		t.Errorf("configured host: %d, want 200", code)
	}
}
