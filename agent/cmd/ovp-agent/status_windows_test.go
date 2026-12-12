package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// The status file is not available on Windows (decision P3-p): a configured
// path is ignored with one warning.
func TestServeIgnoresTheStatusFileOnWindows(t *testing.T) {
	resetDeep(t)
	_, errOut := capture(t)
	hub := newMiniHub(t, "ovp_dev_issued")
	statusPath := filepath.Join(t.TempDir(), "status.json")
	cfg := &config.Config{
		Hub: hub.srv.URL, EnrollToken: "ovp_enr_test", StateDir: t.TempDir(),
		Collectors: "all", ProbeAllow: "local", LogLevel: "warn", StatusFile: statusPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- serve(ctx, cfg, clock.Real(), func(int) {}) }()
	wait(t, hub.hellos, "Hello")
	wait(t, hub.reports, "the first Report")
	cancel()
	wait(t, done, "serve to return")

	if _, err := os.Stat(statusPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a status file was written on Windows: %v", err)
	}
	if n := strings.Count(errOut.String(), "status_file is not available on Windows"); n != 1 {
		t.Errorf("%d warnings, want 1:\n%s", n, errOut)
	}
}
