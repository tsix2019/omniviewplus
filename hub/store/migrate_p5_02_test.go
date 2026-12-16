package store_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func p502Exec(t *testing.T, st *store.Store, query string, args ...any) error {
	t.Helper()
	return st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
}

func TestMigrationAnomalyRebuildsAlertRules(t *testing.T) {
	st := openUpgradedWith(t,
		`INSERT INTO alert_rules (id, name, scope_type, scope_value, kind, metric, label, op, threshold,
		   recover_threshold, duration_sec, severity, repeat_sec, channel_ids, enabled, created_at)
		 VALUES (7, 'High CPU usage', 'group', 'edge', 'metric', 'cpu.usage', '', '>', 90,
		   80, 300, 'critical', 600, '[3,5]', 0, 1234)`,
		`INSERT INTO alert_rules (id, name, scope_type, kind, created_at) VALUES (9, 'Device offline', 'global', 'offline', 1235)`)
	db := st.Reader()

	var (
		name, scopeType, scopeValue, kind, metric, label, op, severity, channels, escChannels string
		threshold                                                                             float64
		recover                                                                               sql.NullFloat64
		duration, repeat, enabled, created, escAfter, both                                    int64
	)
	if err := db.QueryRow(`SELECT name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold,
		duration_sec, severity, repeat_sec, channel_ids, enabled, created_at, escalate_after_sec, escalate_channel_ids,
		direction_both FROM alert_rules WHERE id = 7`).Scan(&name, &scopeType, &scopeValue, &kind, &metric, &label, &op,
		&threshold, &recover, &duration, &severity, &repeat, &channels, &enabled, &created, &escAfter, &escChannels, &both); err != nil {
		t.Fatal(err)
	}
	if name != "High CPU usage" || scopeType != "group" || scopeValue != "edge" || kind != "metric" || metric != "cpu.usage" ||
		label != "" || op != ">" || threshold != 90 || !recover.Valid || recover.Float64 != 80 || duration != 300 ||
		severity != "critical" || repeat != 600 || channels != "[3,5]" || enabled != 0 || created != 1234 {
		t.Fatal("the phase-1 rule row was not copied unchanged")
	}
	if escAfter != 0 || escChannels != "[]" || both != 0 {
		t.Fatalf("new column defaults = (%d, %q, %d), want (0, \"[]\", 0)", escAfter, escChannels, both)
	}

	// Column defaults survive the rebuild.
	if err := db.QueryRow(`SELECT label, op, recover_threshold, severity, repeat_sec, enabled FROM alert_rules WHERE id = 9`).
		Scan(&label, &op, &recover, &severity, &repeat, &enabled); err != nil {
		t.Fatal(err)
	}
	if label != "*" || op != ">" || recover.Valid || severity != "warning" || repeat != 1800 || enabled != 1 {
		t.Fatalf("defaults of rule 9 changed: %q %q %v %q %d %d", label, op, recover.Valid, severity, repeat, enabled)
	}

	// kind 'anomaly' is accepted now and ids continue after the copied rows.
	if err := p502Exec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, label, threshold, duration_sec, direction_both, created_at)
		VALUES ('CPU anomaly', 'global', 'anomaly', 'cpu.usage', '', 3, 900, 1, 2000)`); err != nil {
		t.Fatalf("kind 'anomaly' rejected: %v", err)
	}
	var id int64
	if err := db.QueryRow(`SELECT id FROM alert_rules WHERE kind = 'anomaly'`).Scan(&id); err != nil || id != 10 {
		t.Fatalf("anomaly rule id = %d (%v), want 10", id, err)
	}

	// The other CHECK constraints are still in force.
	for what, q := range map[string]string{
		"kind":       `INSERT INTO alert_rules (name, scope_type, kind, created_at) VALUES ('x', 'global', 'bogus', 1)`,
		"scope_type": `INSERT INTO alert_rules (name, scope_type, kind, created_at) VALUES ('x', 'planet', 'metric', 1)`,
		"op":         `INSERT INTO alert_rules (name, scope_type, kind, op, created_at) VALUES ('x', 'global', 'metric', '=', 1)`,
		"severity":   `INSERT INTO alert_rules (name, scope_type, kind, severity, created_at) VALUES ('x', 'global', 'metric', 'fatal', 1)`,
	} {
		if err := p502Exec(t, st, q); err == nil {
			t.Errorf("the %s CHECK accepted an invalid value", what)
		}
	}

	var leftovers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'alert_rules_new'`).Scan(&leftovers); err != nil {
		t.Fatal(err)
	}
	if leftovers != 0 {
		t.Error("alert_rules_new still exists")
	}
}
