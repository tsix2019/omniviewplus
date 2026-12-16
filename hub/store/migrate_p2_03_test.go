package store_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// openUpgraded builds a phase-1 (user_version=1) database containing one
// device, one rule and one firing alert, then opens it through store.Open so
// that every later migration runs against existing data.
func openUpgraded(t *testing.T) *store.Store {
	t.Helper()
	return openUpgradedWith(t,
		`INSERT INTO devices (id, name, token_hash, created_at) VALUES (1, 'd1', 'h1', 1)`,
		`INSERT INTO alert_rules (id, name, scope_type, kind, metric, created_at)
		 VALUES (1, 'cpu', 'global', 'metric', 'cpu.usage', 1)`,
		`INSERT INTO alerts (id, rule_id, device_id, key, kind, severity, title, detail, fired_at)
		 VALUES (1, 1, 1, 'rule:1:dev:1:', 'metric', 'warning', 't', 'd', 1)`)
}

// openUpgradedWith builds a phase-1 (user_version=1) database, runs the
// fixture statements on it and opens it through store.Open, so every later
// migration runs against existing data.
func openUpgradedWith(t *testing.T, fixture ...string) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ovp.db")
	schema, err := os.ReadFile("testdata/schema_v1.sql")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append([]string{string(schema), `PRAGMA user_version = 1`}, fixture...) {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), path, clock.NewFake(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatalf("open upgraded db: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestMigration3KeepsDataAndAddsEscalationColumns(t *testing.T) {
	st := openUpgraded(t)
	db := st.Reader()

	var after int64
	var chans string
	if err := db.QueryRow(`SELECT escalate_after_sec, escalate_channel_ids FROM alert_rules WHERE id = 1`).Scan(&after, &chans); err != nil {
		t.Fatal(err)
	}
	if after != 0 || chans != "[]" {
		t.Fatalf("rule defaults = (%d, %q), want (0, \"[]\")", after, chans)
	}

	var title string
	var esc sql.NullInt64
	if err := db.QueryRow(`SELECT title, escalated_at FROM alerts WHERE id = 1`).Scan(&title, &esc); err != nil {
		t.Fatal(err)
	}
	if title != "t" || esc.Valid {
		t.Fatalf("alert = (%q, escalated valid=%v), want (\"t\", false)", title, esc.Valid)
	}
}

// The alerts table is rebuilt: every phase-1 column value survives, device_id
// becomes nullable, and both indexes exist again with their original meaning.
func TestMigration3RebuildsAlerts(t *testing.T) {
	st := openUpgraded(t)
	ctx := context.Background()
	db := st.Reader()

	var (
		ruleID, deviceID, firedAt, lastNotified int64
		key, kind, severity, detail, ackedBy    string
		value                                   sql.NullFloat64
		resolvedAt, ackedAt                     sql.NullInt64
	)
	if err := db.QueryRow(`SELECT rule_id, device_id, key, kind, severity, detail, value, fired_at,
		resolved_at, last_notified_at, acked_by, acked_at FROM alerts WHERE id = 1`).Scan(
		&ruleID, &deviceID, &key, &kind, &severity, &detail, &value, &firedAt,
		&resolvedAt, &lastNotified, &ackedBy, &ackedAt); err != nil {
		t.Fatal(err)
	}
	if ruleID != 1 || deviceID != 1 || key != "rule:1:dev:1:" || kind != "metric" || severity != "warning" ||
		detail != "d" || value.Valid || firedAt != 1 || resolvedAt.Valid || lastNotified != 0 || ackedBy != "" || ackedAt.Valid {
		t.Fatal("the phase-1 alert row was not copied unchanged")
	}

	for _, name := range []string{"alerts_firing", "alerts_fired"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND tbl_name = 'alerts' AND name = ?`, name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("index %s missing after the rebuild", name)
		}
	}
	var leftovers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'alerts_new'`).Scan(&leftovers); err != nil {
		t.Fatal(err)
	}
	if leftovers != 0 {
		t.Error("alerts_new still exists")
	}

	// device_id may now be NULL (alerts of probes run by the hub itself).
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO alerts (id, rule_id, device_id, key, kind, severity, title, detail, fired_at)
			VALUES (2, 1, NULL, 'probe:9', 'probe', 'critical', 'p', 'd', 2)`)
		return err
	}); err != nil {
		t.Fatalf("NULL device_id rejected: %v", err)
	}

	// alerts_firing is still unique per key among unresolved alerts ...
	err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO alerts (rule_id, device_id, key, kind, severity, title, detail, fired_at)
			VALUES (1, 1, 'rule:1:dev:1:', 'metric', 'warning', 't', 'd', 3)`)
		return err
	})
	if err == nil {
		t.Fatal("a second firing alert with the same key was accepted")
	}
	// ... and allows the key again once the first one is resolved.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE alerts SET resolved_at = 4 WHERE id = 1`); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO alerts (id, rule_id, device_id, key, kind, severity, title, detail, fired_at)
			VALUES (3, 1, 1, 'rule:1:dev:1:', 'metric', 'warning', 't', 'd', 5)`)
		return err
	}); err != nil {
		t.Fatalf("re-firing after resolve rejected: %v", err)
	}

	// Deleting the device still removes its alerts and leaves device-less ones.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM devices WHERE id = 1`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var ids string
	if err := st.Reader().QueryRow(`SELECT COALESCE(group_concat(id), '') FROM alerts`).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	if ids != "2" {
		t.Fatalf("alerts left after deleting the device = %q, want \"2\"", ids)
	}
}

func TestMigration3TrafficTables(t *testing.T) {
	st := openUpgraded(t)
	ctx := context.Background()

	err := st.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO traffic_plans (device_id, cycle_kind, anchor_at, updated_at) VALUES (1, 'monthly', 5, 6)`); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO traffic_usage (device_id, cycle_start) VALUES (1, 5)`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	var iface, tz, direction, price string
	var day, days int
	var quota int64
	var expires sql.NullInt64
	if err := st.Reader().QueryRow(`SELECT iface, cycle_day, cycle_days, tz, quota_bytes, direction, expires_at, price
		FROM traffic_plans WHERE device_id = 1`).Scan(&iface, &day, &days, &tz, &quota, &direction, &expires, &price); err != nil {
		t.Fatal(err)
	}
	if iface != "" || day != 1 || days != 30 || tz != "UTC" || quota != 0 || direction != "both" || expires.Valid || price != "" {
		t.Fatalf("plan defaults wrong: %q %d %d %q %d %q %v %q", iface, day, days, tz, quota, direction, expires.Valid, price)
	}

	var rx, tx, adjRX, adjTX int64
	var lastRX, lastTX sql.NullFloat64
	if err := st.Reader().QueryRow(`SELECT rx, tx, adj_rx, adj_tx, last_rx_total, last_tx_total
		FROM traffic_usage WHERE device_id = 1 AND cycle_start = 5`).Scan(&rx, &tx, &adjRX, &adjTX, &lastRX, &lastTX); err != nil {
		t.Fatal(err)
	}
	if rx != 0 || tx != 0 || adjRX != 0 || adjTX != 0 || lastRX.Valid || lastTX.Valid {
		t.Fatal("usage defaults wrong")
	}

	// CHECK constraints reject unknown enum values.
	err = st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE traffic_plans SET cycle_kind = 'weekly' WHERE device_id = 1`)
		return err
	})
	if err == nil {
		t.Fatal("cycle_kind CHECK did not reject 'weekly'")
	}
	err = st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE traffic_plans SET direction = 'sum' WHERE device_id = 1`)
		return err
	})
	if err == nil {
		t.Fatal("direction CHECK did not reject 'sum'")
	}

	// Deleting the device cascades to both tables.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM devices WHERE id = 1`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.Reader().QueryRow(`SELECT (SELECT COUNT(*) FROM traffic_plans) + (SELECT COUNT(*) FROM traffic_usage)`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d traffic rows survived device deletion", n)
	}
}
