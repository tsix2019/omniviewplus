package collector

import (
	"testing"
	"time"
)

// User decision 3: only abnormal exits count; docker stop (143), docker kill
// and a stop that timed out (137) do not.
func TestContainerCrashedValue(t *testing.T) {
	start := time.UnixMilli(1790000000000)
	recent := start.Add(-time.Hour)
	cases := []struct {
		state string
		oom   bool
		exit  int
		want  float64
	}{
		{"exited", false, 1, 1},
		{"exited", false, 2, 1},
		{"exited", false, 255, 1},
		{"exited", true, 137, 1}, // killed for running out of memory
		{"exited", true, 0, 1},
		{"dead", false, 1, 1},
		{"exited", false, 0, 0},
		{"exited", false, 137, 0}, // docker kill, or docker stop after its timeout
		{"exited", false, 143, 0}, // docker stop
		{"running", false, 1, 0},
		{"restarting", false, 1, 0}, // the restart policy is already at work
		{"paused", true, 1, 0},
		{"created", false, 0, 0}, // never started
	}
	for _, c := range cases {
		if got := containerCrashedValue(c.state, c.oom, c.exit, recent, start); got != c.want {
			t.Errorf("containerCrashedValue(%q, %v, %d) = %v, want %v", c.state, c.oom, c.exit, got, c.want)
		}
	}
}

// P6-y: only an abnormal exit at or after (collector start - 24 h) counts, and
// it keeps counting however long the collector runs.
func TestContainerCrashedValueWindow(t *testing.T) {
	start := time.UnixMilli(1790000000000)
	cases := []struct {
		name  string
		state string
		fin   time.Time
		want  float64
	}{
		{"crash 1 h before start", "exited", start.Add(-time.Hour), 1},
		{"crash just inside 24 h before start", "exited", start.Add(-24 * time.Hour), 1},
		{"crash 25 h before start", "exited", start.Add(-25 * time.Hour), 0},
		{"crash after start", "exited", start.Add(3 * 24 * time.Hour), 1},
		{"zero time", "exited", time.Time{}, 0},
		{"running", "running", start.Add(-time.Hour), 0},
	}
	for _, c := range cases {
		if got := containerCrashedValue(c.state, false, 1, c.fin, start); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// Preflight C1: a stopped container with a health check reports 1, so a firing
// health alert resolves when the container stops.
func TestContainerHealthValue(t *testing.T) {
	cases := []struct {
		state, status string
		want          float64
		ok            bool
	}{
		{"running", "healthy", 1, true},
		{"running", "unhealthy", 0, true},
		{"running", "starting", 0, false},
		{"running", "none", 0, false},
		{"running", "", 0, false},
		{"exited", "unhealthy", 1, true}, // the daemon reports a stopped container as unhealthy
		{"exited", "healthy", 1, true},
		{"exited", "starting", 1, true},
		{"restarting", "unhealthy", 1, true},
		{"created", "starting", 1, true},
		{"exited", "none", 0, false}, // no health check: nothing to report
		{"exited", "", 0, false},
	}
	for _, c := range cases {
		v, ok := containerHealthValue(c.state, c.status)
		if ok != c.ok || (ok && v != c.want) {
			t.Errorf("containerHealthValue(%q, %q) = %v, %v, want %v, %v", c.state, c.status, v, ok, c.want, c.ok)
		}
	}
}

func TestRestartHistory(t *testing.T) {
	t0 := time.UnixMilli(1790000000000)
	var h restartHistory
	steps := []struct {
		at    time.Duration // since t0
		count int
		want  int
	}{
		{0, 5, 0}, // first reading: the baseline, not 5 restarts
		{10 * time.Second, 6, 1},
		{2*time.Minute + 10*time.Second, 7, 2},
		{4*time.Minute + 10*time.Second, 8, 3},  // three restarts within ten minutes
		{14 * time.Minute, 8, 1},                // the window starts 10 s before the last restart
		{14*time.Minute + 10*time.Second, 8, 0}, // ten minutes after the last restart
		{20 * time.Minute, 8, 0},
		{20*time.Minute + 10*time.Second, 2, 0}, // the count went down: start over
		{20*time.Minute + 20*time.Second, 3, 1},
	}
	var n int
	for _, s := range steps {
		h, n = h.observe(t0.Add(s.at), s.count)
		if n != s.want {
			t.Fatalf("at %v with count %d: %d recent restarts, want %d (history %+v)", s.at, s.count, n, s.want, h)
		}
	}
	// Only the baseline and the changes inside the window are kept.
	if len(h) != 2 {
		t.Fatalf("history holds %d points, want 2: %+v", len(h), h)
	}
	// An unchanged count adds no point, however long it holds.
	var flat restartHistory
	for i := 0; i < 1000; i++ {
		flat, _ = flat.observe(t0.Add(time.Duration(i)*10*time.Second), 4)
	}
	if len(flat) != 1 {
		t.Fatalf("a steady count kept %d points, want 1", len(flat))
	}
}
