package collector

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/dockerapi/dockertest"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// The collector reports the alert metrics as unsupported together with the
// others when it cannot reach the daemon.
func TestContainersMetricsListTheAlertMetrics(t *testing.T) {
	for _, m := range []string{metrics.ContainerCrashed, metrics.ContainerHealth, metrics.ContainerRestartsRecent} {
		if !slices.Contains(containersMetrics, m) {
			t.Errorf("containersMetrics lacks %s", m)
		}
	}
}

// Acceptance 1 (phase 6): a container that exits with code 1 or is killed for
// running out of memory reports container.crashed 1; docker stop (143) and
// docker kill (137) report 0; running, restarting and never-started
// containers report 0; a crashed container that runs again goes back to 0.
func TestContainersReportCrashes(t *testing.T) {
	clk := testClock()
	fin := clk.Now().Add(-time.Hour)
	f := dockertest.New(
		&dockertest.Container{ID: "id-app", Name: "app", Image: "busybox", State: "running"},
		&dockertest.Container{ID: "id-stopped", Name: "stopped", Image: "busybox", State: "exited", ExitCode: 143, FinishedAt: fin},
		&dockertest.Container{ID: "id-killed", Name: "killed", Image: "busybox", State: "exited", ExitCode: 137, FinishedAt: fin},
		&dockertest.Container{ID: "id-oom", Name: "oom", Image: "busybox", State: "exited", ExitCode: 137, OOMKilled: true, FinishedAt: fin},
		&dockertest.Container{ID: "id-failed", Name: "failed", Image: "busybox", State: "exited", ExitCode: 1, FinishedAt: fin},
		&dockertest.Container{ID: "id-old", Name: "old", Image: "busybox", State: "exited", ExitCode: 1, FinishedAt: clk.Now().Add(-25 * time.Hour)},
		&dockertest.Container{ID: "id-nofin", Name: "nofin", Image: "busybox", State: "exited", ExitCode: 1},
		&dockertest.Container{ID: "id-fresh", Name: "fresh", Image: "busybox", State: "created"},
		&dockertest.Container{ID: "id-looping", Name: "looping", Image: "busybox", State: "restarting", ExitCode: 1},
	)
	defer f.Close()
	c := newTestContainers(f.Host(), clk)
	ctx := context.Background()

	out, _ := c.Collect(ctx, 0, nil)
	want := map[string]float64{"app": 0, "stopped": 0, "killed": 0, "oom": 1, "failed": 1, "old": 0, "nofin": 0, "fresh": 0, "looping": 0}
	for name, w := range want {
		if got := sampleValue(t, out, metrics.ContainerCrashed, name); got != w {
			t.Errorf("container.crashed{%s} = %v, want %v", name, got, w)
		}
	}

	// docker start: the failed container runs again, so its alert can resolve.
	f.Update("failed", func(c *dockertest.Container) { c.State, c.ExitCode = "running", 0 })
	clk.Advance(10 * time.Second)
	out, _ = c.Collect(ctx, 0, nil)
	if got := sampleValue(t, out, metrics.ContainerCrashed, "failed"); got != 0 {
		t.Errorf("container.crashed{failed} after a restart = %v, want 0", got)
	}

	// The window is anchored to the collector start, so a crash that is still
	// down keeps reporting 1 days later; the 25 h old one stays 0.
	clk.Advance(3 * 24 * time.Hour)
	out, _ = c.Collect(ctx, 0, nil)
	for name, w := range map[string]float64{"oom": 1, "old": 0} {
		if got := sampleValue(t, out, metrics.ContainerCrashed, name); got != w {
			t.Errorf("container.crashed{%s} 3 days later = %v, want %v", name, got, w)
		}
	}
}

// Acceptance 2 (phase 6): container.restarts_recent is the increase of the
// restart count over the last 10 minutes, starting from the first reading.
func TestContainersReportRecentRestarts(t *testing.T) {
	f := dockertest.New(&dockertest.Container{ID: "id-loop", Name: "loop", Image: "busybox", State: "running", RestartCount: 5})
	defer f.Close()
	clk := testClock()
	c := newTestContainers(f.Host(), clk)
	ctx := context.Background()

	steps := []struct {
		advance time.Duration
		count   int
		want    float64
	}{
		{0, 5, 0}, // the agent starts: older restarts do not count
		{10 * time.Second, 6, 1},
		{2 * time.Minute, 7, 2},
		{2 * time.Minute, 8, 3},                 // the default rule (> 2) fires
		{10*time.Minute - 10*time.Second, 8, 1}, // only the last restart is still inside the window
		{10 * time.Second, 8, 0},                // ten minutes without a restart: the rule recovers
	}
	for i, s := range steps {
		f.Update("loop", func(c *dockertest.Container) { c.RestartCount = s.count })
		clk.Advance(s.advance)
		out, _ := c.Collect(ctx, 0, nil)
		if got := sampleValue(t, out, metrics.ContainerRestartsRecent, "loop"); got != s.want {
			t.Fatalf("step %d: container.restarts_recent = %v, want %v", i, got, s.want)
		}
	}
}

// A container created inside the window counts its restarts from zero at its
// creation, not from the agent's first reading: a fast crash loop can restart
// it before the agent first sees it (found on real Docker, where a new
// container was first read at RestartCount 1 and topped out at 2). A
// container created before the window keeps the first reading as its base.
func TestContainersCountRestartsOfANewContainerFromCreation(t *testing.T) {
	clk := testClock()
	created := clk.Now().Add(-30 * time.Second).Unix()
	old := clk.Now().Add(-20 * time.Minute).Unix()
	f := dockertest.New(
		&dockertest.Container{ID: "id-new", Name: "new", Image: "busybox", State: "running", Created: created, RestartCount: 3},
		&dockertest.Container{ID: "id-old", Name: "old", Image: "busybox", State: "running", Created: old, RestartCount: 3},
	)
	defer f.Close()
	c := newTestContainers(f.Host(), clk)
	ctx := context.Background()

	out, _ := c.Collect(ctx, 0, nil)
	if got := sampleValue(t, out, metrics.ContainerRestartsRecent, "new"); got != 3 {
		t.Errorf("container.restarts_recent{new} = %v, want 3 (counted from creation)", got)
	}
	if got := sampleValue(t, out, metrics.ContainerRestartsRecent, "old"); got != 0 {
		t.Errorf("container.restarts_recent{old} = %v, want 0 (created before the window)", got)
	}
	// Ten minutes after its creation the new container's early restarts leave the window.
	clk.Advance(10 * time.Minute)
	out, _ = c.Collect(ctx, 0, nil)
	if got := sampleValue(t, out, metrics.ContainerRestartsRecent, "new"); got != 0 {
		t.Errorf("after the window: container.restarts_recent{new} = %v, want 0", got)
	}
}

// Acceptance 3 (phase 6): container.health is 1 or 0 for running containers
// whose health check says healthy or unhealthy, and absent for starting or no
// health check; a stopped container with a health check reports 1 (correction
// C1) so a firing health alert resolves and a stop does not raise a new one.
func TestContainersReportHealth(t *testing.T) {
	f := dockertest.New(
		&dockertest.Container{ID: "id-ok", Name: "ok", Image: "busybox", State: "running", Health: "healthy"},
		&dockertest.Container{ID: "id-sick", Name: "sick", Image: "busybox", State: "running", Health: "unhealthy"},
		&dockertest.Container{ID: "id-boot", Name: "boot", Image: "busybox", State: "running", Health: "starting"},
		&dockertest.Container{ID: "id-plain", Name: "plain", Image: "busybox", State: "running"},
		&dockertest.Container{ID: "id-down", Name: "down", Image: "busybox", State: "exited", Health: "unhealthy", ExitCode: 143},
	)
	defer f.Close()
	clk := testClock()
	c := newTestContainers(f.Host(), clk)
	ctx := context.Background()

	out, _ := c.Collect(ctx, 0, nil)
	if got := sampleValue(t, out, metrics.ContainerHealth, "ok"); got != 1 {
		t.Errorf("container.health{ok} = %v, want 1", got)
	}
	if got := sampleValue(t, out, metrics.ContainerHealth, "sick"); got != 0 {
		t.Errorf("container.health{sick} = %v, want 0", got)
	}
	if got := sampleValue(t, out, metrics.ContainerHealth, "down"); got != 1 {
		t.Errorf("container.health{down} = %v, want 1 (stopped with a health check)", got)
	}
	for _, name := range []string{"boot", "plain"} {
		if hasSample(out, metrics.ContainerHealth, name) {
			t.Errorf("container.health{%s} reported, want none", name)
		}
	}

	f.Update("sick", func(c *dockertest.Container) { c.Health = "healthy" })
	clk.Advance(10 * time.Second)
	out, _ = c.Collect(ctx, 0, nil)
	if got := sampleValue(t, out, metrics.ContainerHealth, "sick"); got != 1 {
		t.Errorf("container.health{sick} after recovery = %v, want 1", got)
	}
}
