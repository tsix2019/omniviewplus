//go:build !windows

package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/status"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// waitStatus polls the status file until ok accepts it. The writer runs on
// its own goroutine with the real clock, so the wait is a bounded poll.
func waitStatus(t *testing.T, path string, ok func(status.File) bool) status.File {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		f, err := status.Read(path)
		if err == nil && ok(f) {
			return f
		}
		if time.Now().After(deadline) {
			t.Fatalf("the status file never reached the expected state: %+v, %v", f, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestServeWritesTheStatusFile(t *testing.T) {
	resetDeep(t)
	capture(t)
	hub := newMiniHub(t, "ovp_dev_issued")
	dir := t.TempDir()
	statusPath := filepath.Join(dir, "run", "status.json")
	cfg := &config.Config{
		Hub: hub.srv.URL, EnrollToken: "ovp_enr_test", StateDir: dir,
		Collectors: "all", ProbeAllow: "local", LogLevel: "warn", StatusFile: statusPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- serve(ctx, cfg, clock.Real(), func(int) {}) }()
	wait(t, hub.hellos, "Hello")
	wait(t, hub.reports, "the first Report")

	f := waitStatus(t, statusPath, func(f status.File) bool { return f.Connected && f.DeviceID == 42 })
	if f.Hub != hub.srv.URL || f.PID != os.Getpid() || f.Version != meta.Version || f.LastError != "" {
		t.Errorf("status = %+v", f)
	}

	cancel()
	wait(t, done, "serve to return")
	if _, err := os.Stat(statusPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("status file left behind after a clean stop: %v", err)
	}
}

// OnConnError is wired to the status file: a hub that cannot be reached
// shows up as connected=false with the reason.
func TestServeStatusFileShowsConnectionErrors(t *testing.T) {
	resetDeep(t)
	capture(t)
	gone := httptest.NewServer(nil)
	gone.Close()
	statusPath := filepath.Join(t.TempDir(), "status.json")
	cfg := &config.Config{
		Hub: gone.URL, Token: "ovp_dev_x", StateDir: t.TempDir(),
		Collectors: "all", ProbeAllow: "local", LogLevel: "warn", StatusFile: statusPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- serve(ctx, cfg, clock.Real(), func(int) {}) }()

	f := waitStatus(t, statusPath, func(f status.File) bool { return f.LastError != "" })
	if f.Connected || f.DeviceID != 0 || f.LastReportAt != 0 {
		t.Errorf("status = %+v", f)
	}
	cancel()
	wait(t, done, "serve to return")
}

// OnReportSent is wired to the status file: last_report_at is the
// collection time of the last report sent. It changes no state by itself,
// so it lands with the next periodic write.
func TestServeStatusFileRecordsTheLastReport(t *testing.T) {
	resetDeep(t)
	capture(t)
	hub := newMiniHub(t, "ovp_dev_issued")
	dir := t.TempDir()
	statusPath := filepath.Join(dir, "status.json")
	cfg := &config.Config{
		Hub: hub.srv.URL, EnrollToken: "ovp_enr_test", StateDir: dir,
		Collectors: "host", ProbeAllow: "local", LogLevel: "warn", StatusFile: statusPath,
	}
	t0 := time.Unix(1_800_000_000, 0)
	clk := clock.NewFake(t0)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- serve(ctx, cfg, clk, func(int) {}) }()
	wait(t, hub.reports, "the first Report")
	waitStatus(t, statusPath, func(f status.File) bool { return f.Connected })

	// Bounded poll: each step fires the writer's 30-second ticker.
	deadline := time.Now().Add(30 * time.Second)
	for {
		clk.Advance(status.Interval)
		f, err := status.Read(statusPath)
		if err == nil && f.LastReportAt >= t0.Unix() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("last_report_at never set: %+v, %v", f, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	wait(t, done, "serve to return")
}
