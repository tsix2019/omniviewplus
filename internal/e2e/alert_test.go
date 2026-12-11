//go:build e2e

package e2e

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"
)

// alertRow is one row of the alerts table.
type alertRow struct {
	ID         int64
	Key        string
	Detail     string
	FiredAt    int64
	ResolvedAt sql.NullInt64
}

// offlineAlerts returns the device's offline alerts, oldest first. A failing
// query fails the test. Call it from the test goroutine only.
func (h *Hub) offlineAlerts(deviceID int64) []alertRow {
	h.t.Helper()
	rows, err := h.db().Query(`
		SELECT id, key, detail, fired_at, resolved_at FROM alerts
		WHERE device_id = ? AND kind = 'offline' ORDER BY id`, deviceID)
	if err != nil {
		h.t.Fatalf("query alerts: %v", err)
	}
	defer rows.Close()
	var out []alertRow
	for rows.Next() {
		var a alertRow
		if err := rows.Scan(&a.ID, &a.Key, &a.Detail, &a.FiredAt, &a.ResolvedAt); err != nil {
			h.t.Fatalf("scan alerts: %v", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		h.t.Fatalf("query alerts: %v", err)
	}
	return out
}

// The agent process dies: its offline alert fires and is stored as firing.
// The agent comes back: the same alert is stored as resolved (spec 17,
// "告警触发与恢复").
func TestAlertFiresAndRecovers(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about two and a half minutes (startup grace of offline rules)")
	}
	t.Parallel()
	hub, agent, dev := startPair(t)

	// An offline rule for this device that is stricter than the 90s
	// default. The hub raises its 1s threshold to three report intervals.
	effective := 3 * reportInterval
	rule := fmt.Sprintf(`{"name":"e2e offline","scope_type":"device","scope_value":"%d","kind":"offline","threshold":1,"severity":"critical","repeat_sec":0}`, dev.ID)
	if code, body := hub.post("/api/v1/rules", rule); code != 201 {
		t.Fatalf("create rule: %d %s", code, body)
	}
	// The agent reports every interval, so nothing fires while it runs.
	waitFor(t, 60*time.Second, "three more reports", func() bool {
		return len(hub.sampleTimes(dev.ID, "mem.usage")) >= 4
	})
	if as := hub.offlineAlerts(dev.ID); len(as) != 0 {
		t.Fatalf("offline alert while the agent was reporting: %+v", as)
	}

	agent.Stop() // kills the process
	killed := time.Now().UnixMilli()

	// Offline rules are not judged during the hub's 120s startup grace;
	// after it the next 10s evaluation sees the gap.
	var fired alertRow
	waitFor(t, 4*time.Minute, "the offline alert to be stored as firing", func() bool {
		as := hub.offlineAlerts(dev.ID)
		if len(as) == 0 {
			return false
		}
		fired = as[len(as)-1]
		return true
	})
	if fired.ResolvedAt.Valid {
		t.Fatalf("the offline alert was stored already resolved: %+v", fired)
	}
	if want := fmt.Sprintf("offline:dev:%d", dev.ID); fired.Key != want {
		t.Errorf("alert key = %q, want %q", fired.Key, want)
	}
	// last_seen no longer moves: it is the agent's last report.
	var lastSeen int64
	for _, d := range hub.devices() {
		if d.ID == dev.ID {
			lastSeen = d.LastSeen
		}
	}
	if fired.FiredAt <= killed || fired.FiredAt-lastSeen <= effective.Milliseconds() {
		t.Errorf("alert fired at %d; want it after the kill at %d and more than %s after the last report at %d", fired.FiredAt, killed, effective, lastSeen)
	}
	if want := fmt.Sprintf("(threshold %ds)", int(effective.Seconds())); !strings.Contains(fired.Detail, want) {
		t.Errorf("alert detail %q should name the effective threshold %q", fired.Detail, want)
	}

	agent.Start()
	restarted := time.Now().UnixMilli()
	var resolved alertRow
	waitFor(t, 90*time.Second, "the offline alert to be stored as resolved", func() bool {
		as := hub.offlineAlerts(dev.ID)
		if len(as) == 0 {
			return false
		}
		resolved = as[len(as)-1]
		return resolved.ResolvedAt.Valid
	})
	if resolved.ID != fired.ID {
		t.Fatalf("a different alert was resolved: fired %+v, resolved %+v", fired, resolved)
	}
	if resolved.ResolvedAt.Int64 < restarted {
		t.Errorf("alert resolved at %d, before the agent was restarted at %d", resolved.ResolvedAt.Int64, restarted)
	}
	if as := hub.offlineAlerts(dev.ID); len(as) != 1 {
		t.Errorf("want exactly one offline alert for the outage, got %+v", as)
	}
}
