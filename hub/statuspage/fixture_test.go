package statuspage

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// Distinctive internal values. None of them may ever appear in a public
// response; the ids are long so that a text scan cannot match by chance.
const (
	fxDeviceID   = int64(987654321)
	fxProbeID    = int64(876543219)
	fxDeviceName = "internal-name-qq7"
	fxHostname   = "leak-host-zz91.internal"
	fxIP         = "203.0.113.77"
	fxPrivateIP  = "10.11.12.13"
	fxProbeName  = "internal-probe-kk3"
	fxTarget     = "https://secret-target.example/health"
	fxSlug       = "main"
)

// seedFixture creates one device, one probe, their history, and a status
// page "main" titled "Example Status" with items [heading "Core",
// device "Public API", probe "Website"] and one incident "Planned work".
//
// The environment must come from newEnv, which puts the clock at fxNow
// (2027-03-01T12:00:00Z). History relative to that clock: the device
// was offline from 36 to 30 hours ago (00:00-06:00 UTC yesterday); the
// probe has 720 hourly buckets of 60 checks, all passing except the
// bucket five hours ago, where 30 of 60 passed.
func seedFixture(t *testing.T, env *hubtest.Env, published bool, domain string) *store.StatusPage {
	t.Helper()
	ctx := context.Background()
	now := nowMS(env)

	execSQL(t, env, `INSERT INTO devices(id, name, token_hash, hostname, last_ip, last_seen, created_at) VALUES (?, ?, 'fx-hash', ?, ?, ?, ?)`,
		fxDeviceID, fxDeviceName, fxHostname, fxIP, now-10_000, now-40*dayMS)
	execSQL(t, env, `INSERT INTO device_inventory(device_id, kind, json, updated_at) VALUES (?, 'netinfo', ?, ?)`,
		fxDeviceID, `{"private_ips":["`+fxPrivateIP+`"],"public_ip":"`+fxIP+`"}`, now)
	execSQL(t, env, `INSERT INTO probes(id, device_id, name, kind, target, enabled, last_ok, created_at) VALUES (?, ?, ?, 'http', ?, 1, 1, ?)`,
		fxProbeID, fxDeviceID, fxProbeName, fxTarget, now-40*dayMS)
	execSQL(t, env, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at, resolved_at)
		VALUES (NULL, ?, ?, 'offline', 'critical', ?, ?, ?, ?)`,
		fxDeviceID, fmt.Sprintf("offline:dev:%d", fxDeviceID), fxDeviceName+" is offline", "host "+fxHostname,
		now-36*hourMS, now-30*hourMS)

	err := env.Store.Write(ctx, func(tx *sql.Tx) error {
		base := floorHour(now)
		for k := int64(1); k <= 720; k++ {
			ok := 60
			if k == 5 {
				ok = 30
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms) VALUES (?, ?, ?, 60, 12)`,
				fxProbeID, base-k*hourMS, ok); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed probe history: %v", err)
	}

	items := fmt.Sprintf(`[{"type":"heading","id":0,"name":"Core"},{"type":"device","id":%d,"name":"Public API"},{"type":"probe","id":%d,"name":"Website"}]`,
		fxDeviceID, fxProbeID)
	id, err := env.Store.CreateStatusPage(ctx, &store.StatusPage{
		Slug: fxSlug, Title: "Example Status", Description: "Service health", Domain: domain,
		Published: published, Items: items, Theme: "auto",
	}, now)
	if err != nil {
		t.Fatalf("seed page: %v", err)
	}
	if _, err := env.Store.CreateStatusIncident(ctx,
		&store.StatusIncident{PageID: id, Title: "Planned work", Status: "monitoring", Body: "Network maintenance."}, now); err != nil {
		t.Fatalf("seed incident: %v", err)
	}
	page, err := env.Store.GetStatusPage(ctx, id)
	if err != nil {
		t.Fatalf("load page: %v", err)
	}
	return page
}
