package alert_test

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// smartAlerts counts the alerts of the seeded smart.health rule for a device:
// those still firing and all of them (firing or resolved).
func smartAlerts(t *testing.T, env *p2Env, dev int64) (firing, total int) {
	t.Helper()
	err := env.Store.Reader().QueryRow(`SELECT
			COALESCE(SUM(a.resolved_at IS NULL), 0), COUNT(*)
		FROM alerts a JOIN alert_rules r ON r.id = a.rule_id
		WHERE a.device_id = ? AND r.metric = 'smart.health'`, dev).Scan(&firing, &total)
	if err != nil {
		t.Fatal(err)
	}
	return firing, total
}

// writeSmart stores one smart.health sample whose timestamp is `age` in the past.
func writeSmart(t *testing.T, env *p2Env, dev int64, value float64, age time.Duration) {
	t.Helper()
	env.Store.AppendSamples([]store.SamplePoint{{
		DeviceID: dev, Metric: "smart.health", Label: "sda",
		TS: env.Clock.Now().Add(-age).UnixMilli(), Value: value,
	}})
	if err := env.Store.Flush(env.Ctx); err != nil {
		t.Fatal(err)
	}
}

// A failed SMART reading that is 10 minutes old is far beyond 3 × the report
// interval (90 s) but well inside the SMART collector's 30-minute cadence, so
// the seeded rule must fire.
func TestSlowMetricFiresWithinItsExpectedInterval(t *testing.T) {
	env := newP2Env(t)
	dev := env.CreateDevice("nas-1")

	env.Eventually("smart.health < 1 fires on a 10-minute-old sample", func() bool {
		env.Clock.Advance(10 * time.Second)
		env.Store.TouchDevice(dev, env.Clock.Now().UnixMilli()) // keep the device online
		writeSmart(t, env, dev, 0, 10*time.Minute)              // always exactly 10 minutes old
		firing, _ := smartAlerts(t, env, dev)
		return firing == 1
	})
}

// A reading older than 3 × 30 minutes is still "no data": the rule must not
// fire for it. The control device proves that the engine completed at least
// two more evaluation rounds (fire, then resolve) while the stale series stayed
// untouched.
func TestTrulyStaleSlowMetricIsStillNoData(t *testing.T) {
	env := newP2Env(t)
	stale := env.CreateDevice("nas-stale")
	control := env.CreateDevice("nas-control")

	// Written once, already past the 90-minute window, and only getting older.
	writeSmart(t, env, stale, 0, 91*time.Minute)

	round := func(controlValue float64, age time.Duration) {
		env.Clock.Advance(10 * time.Second)
		now := env.Clock.Now().UnixMilli()
		env.Store.TouchDevice(stale, now)
		env.Store.TouchDevice(control, now)
		writeSmart(t, env, control, controlValue, age)
	}

	env.Eventually("control device fires", func() bool {
		round(0, 10*time.Minute)
		firing, _ := smartAlerts(t, env, control)
		return firing == 1
	})
	env.Eventually("control device resolves", func() bool {
		round(1, 0)
		firing, total := smartAlerts(t, env, control)
		return firing == 0 && total == 1
	})

	if _, total := smartAlerts(t, env, stale); total != 0 {
		t.Fatalf("%d alerts for a series with no data for over 90 minutes, want 0", total)
	}
}

// A device that never reports a slow metric at all (no SMART, no pools, no
// systemd, no traffic plan) gets no alert from the seeded rules: with no
// series there is nothing to evaluate, however long the window. The control
// device proves evaluation rounds ran in the meantime.
func TestDeviceWithoutSlowMetricsGetsNoSeededAlert(t *testing.T) {
	env := newP2Env(t)
	bare := env.CreateDevice("vps-no-smart")
	control := env.CreateDevice("nas-control")

	env.Eventually("control device fires", func() bool {
		env.Clock.Advance(10 * time.Second)
		now := env.Clock.Now().UnixMilli()
		env.Store.TouchDevice(bare, now)
		env.Store.TouchDevice(control, now)
		// The bare device reports an ordinary metric only.
		env.Store.AppendSamples([]store.SamplePoint{{DeviceID: bare, Metric: "cpu.usage", TS: now, Value: 5}})
		writeSmart(t, env, control, 0, 10*time.Minute)
		firing, _ := smartAlerts(t, env, control)
		return firing == 1
	})

	var n int
	if err := env.Store.Reader().QueryRow(`SELECT COUNT(*) FROM alerts WHERE device_id = ?`, bare).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d alerts for a device that never reported a slow metric, want 0", n)
	}
}
