package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/baseline"
	"github.com/tsix2019/omniviewplus/hub/config"
)

func TestRetentionStartupWarning(t *testing.T) {
	cases := []struct {
		h1   time.Duration
		warn bool
	}{
		{48 * time.Hour, true}, // the smallest value the configuration accepts
		{14 * 24 * time.Hour, true},
		{15*24*time.Hour - time.Minute, true},
		{15 * 24 * time.Hour, false},
		{8760 * time.Hour, false}, // the default
	}
	for _, c := range cases {
		got := retentionStartupWarning(&config.Config{Retention: config.Retention{H1: c.h1}})
		if (got != "") != c.warn {
			t.Errorf("retention.h1 %s: warning %q, want one: %v", c.h1, got, c.warn)
		}
		if c.warn {
			for _, want := range []string{"retention.h1 is " + c.h1.String(), "anomaly rules", "2 weeks + 1h", "previous period"} {
				if !strings.Contains(got, want) {
					t.Errorf("retention.h1 %s: warning %q does not say %q", c.h1, got, want)
				}
			}
		}
	}
	// The advice covers what a baseline needs: the hour two weeks + 1 h back.
	if need := time.Duration(2*baseline.WeekMS+baseline.HourMS) * time.Millisecond; anomalyH1Advised <= need {
		t.Fatalf("anomalyH1Advised %s does not exceed the %s a baseline needs", anomalyH1Advised, need)
	}
}

// serve logs the warning at startup.
func TestServeLogsRetentionWarning(t *testing.T) {
	s := startServeArgs(t, filepath.Join(t.TempDir(), "data"), "--retention-1m", "48h", "--retention-1h", "48h")
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	logs := s.logs.String()
	if !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "retention.h1 is 48h0m0s") {
		t.Fatalf("no retention.h1 warning in the log:\n%s", logs)
	}
}
