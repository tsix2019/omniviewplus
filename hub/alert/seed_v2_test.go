package alert

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func newP2Store(t *testing.T) (*store.Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func p2ExecSQL(t *testing.T, st *store.Store, q string, args ...any) int64 {
	t.Helper()
	var id int64
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(q, args...)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		return nil
	})
	if err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
	return id
}

const v2Metrics = `('traffic.quota_pct','traffic.days_left','smart.health','pool.health','svc.failed','temp.celsius')`

func countV2Rules(t *testing.T, st *store.Store, where string, args ...any) int {
	t.Helper()
	var n int
	q := `SELECT COUNT(*) FROM alert_rules WHERE metric IN ` + v2Metrics
	if where != "" {
		q += " AND " + where
	}
	if err := st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSeedRulesV2InsertsOnce(t *testing.T) {
	ctx := context.Background()
	st, clk := newP2Store(t)

	for i := 0; i < 2; i++ { // the second call must be a no-op
		if err := SeedRulesV2(ctx, st, clk); err != nil {
			t.Fatal(err)
		}
	}
	if n := countV2Rules(t, st, ""); n != 7 {
		t.Fatalf("%d seeded rules, want 7", n)
	}
	if n := countV2Rules(t, st, `scope_type = 'global' AND scope_value = '' AND kind = 'metric' AND label = '*'
		AND repeat_sec = 1800 AND channel_ids = '[]' AND enabled = 1 AND created_at = ?`, clk.Now().UnixMilli()); n != 7 {
		t.Fatalf("%d rules have the common column values, want 7", n)
	}

	type row struct {
		op        string
		threshold float64
		recover   sql.NullFloat64
		duration  int
		severity  string
	}
	want := []struct {
		metric string
		row
	}{
		{"traffic.quota_pct", row{">", 80, sql.NullFloat64{}, 0, "warning"}},
		{"traffic.quota_pct", row{">", 95, sql.NullFloat64{}, 0, "critical"}},
		{"traffic.days_left", row{"<", 7, sql.NullFloat64{}, 0, "warning"}},
		{"smart.health", row{"<", 1, sql.NullFloat64{}, 0, "critical"}},
		{"pool.health", row{">", 0, sql.NullFloat64{}, 0, "critical"}},
		{"svc.failed", row{">", 0, sql.NullFloat64{}, 300, "warning"}},
		{"temp.celsius", row{">", 85, sql.NullFloat64{Float64: 80, Valid: true}, 300, "warning"}},
	}
	for _, w := range want {
		var got row
		err := st.Reader().QueryRow(`SELECT op, threshold, recover_threshold, duration_sec, severity
			FROM alert_rules WHERE metric = ? AND severity = ?`, w.metric, w.severity).
			Scan(&got.op, &got.threshold, &got.recover, &got.duration, &got.severity)
		if err != nil {
			t.Fatalf("%s/%s: %v", w.metric, w.severity, err)
		}
		if got != w.row {
			t.Errorf("%s: got %+v, want %+v", w.metric, got, w.row)
		}
	}

	if v, ok, err := st.GetSetting(ctx, "seed.rules.v2"); err != nil || !ok || v == "" {
		t.Fatalf("marker = (%q, %v, %v)", v, ok, err)
	}
}

func TestSeedRulesV2NeverRestoresUserChanges(t *testing.T) {
	ctx := context.Background()
	st, clk := newP2Store(t)
	if err := SeedRulesV2(ctx, st, clk); err != nil {
		t.Fatal(err)
	}

	p2ExecSQL(t, st, `UPDATE alert_rules SET threshold = 70, enabled = 0 WHERE metric = 'temp.celsius'`)
	p2ExecSQL(t, st, `DELETE FROM alert_rules WHERE metric = 'pool.health'`)
	p2ExecSQL(t, st, `DELETE FROM alert_rules WHERE metric = 'traffic.quota_pct' AND severity = 'critical'`)

	if err := SeedRulesV2(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if n := countV2Rules(t, st, ""); n != 5 {
		t.Fatalf("%d rules after re-seed, want 5 (deleted rules must stay deleted)", n)
	}
	if n := countV2Rules(t, st, `metric = 'temp.celsius' AND threshold = 70 AND enabled = 0`); n != 1 {
		t.Fatal("edited rule was overwritten")
	}
}

func TestSeedRulesV2SkipsMetricsTheUserAlreadyCovers(t *testing.T) {
	ctx := context.Background()
	st, clk := newP2Store(t)

	// Rules created by the user before upgrading to v0.3.
	p2ExecSQL(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, threshold, created_at)
		VALUES ('my temp', 'global', 'metric', 'temp.celsius', 60, 1)`)
	p2ExecSQL(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, threshold, created_at)
		VALUES ('my quota', 'global', 'metric', 'traffic.quota_pct', 50, 1)`)
	// A device-scoped rule does not count as covering the metric globally.
	p2ExecSQL(t, st, `INSERT INTO alert_rules (name, scope_type, scope_value, kind, metric, threshold, created_at)
		VALUES ('one box', 'device', '1', 'metric', 'svc.failed', 3, 1)`)

	if err := SeedRulesV2(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if n := countV2Rules(t, st, `metric = 'temp.celsius'`); n != 1 {
		t.Errorf("%d temp.celsius rules, want only the user's", n)
	}
	if n := countV2Rules(t, st, `metric = 'traffic.quota_pct'`); n != 1 {
		t.Errorf("%d traffic.quota_pct rules, want only the user's (both seed rules skipped)", n)
	}
	if n := countV2Rules(t, st, `metric = 'svc.failed' AND scope_type = 'global'`); n != 1 {
		t.Errorf("%d global svc.failed rules, want 1 seeded", n)
	}
	if n := countV2Rules(t, st, `metric IN ('traffic.days_left','smart.health','pool.health')`); n != 3 {
		t.Errorf("%d of the uncovered metrics seeded, want 3", n)
	}
}

// openPhase1DB builds a database as a phase-1 hub left it (schema version 1,
// the phase-1 defaults seeded and flagged, then edited by the user), runs
// stmts on it and opens it through store.Open, which migrates it.
func openPhase1DB(t *testing.T, stmts ...string) (*store.Store, *clock.Fake) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ovp.db")
	schema, err := os.ReadFile("../store/testdata/schema_v1.sql")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append([]string{string(schema), `PRAGMA user_version = 1`}, stmts...) {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("fixture %q: %v", q, err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC))
	st, err := store.Open(context.Background(), path, clk)
	if err != nil {
		t.Fatalf("open phase-1 db: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

// phase1Defaults are the rows the phase-1 seed wrote, with the user's later
// edits: CPU threshold raised to 95 and the probe rule deleted.
var phase1Defaults = []string{
	`INSERT INTO alert_rules (id, name, scope_type, kind, metric, label, op, threshold, recover_threshold, duration_sec, severity, created_at) VALUES
		(1, 'Device offline', 'global', 'offline', '', '*', '>', 90, NULL, 0, 'critical', 1),
		(2, 'High CPU usage', 'global', 'metric', 'cpu.usage', '', '>', 95, 80, 300, 'warning', 1),
		(3, 'High memory usage', 'global', 'metric', 'mem.usage', '', '>', 90, 85, 300, 'warning', 1),
		(4, 'Disk almost full', 'global', 'metric', 'disk.usage', '*', '>', 90, 88, 60, 'warning', 1)`,
	`INSERT INTO settings (key, value) VALUES ('alert.defaults_seeded', '1')`,
}

// On a database upgraded from phase 1 the engine adds the v0.3 rules next to
// the existing ones: the phase-1 seed does not run again (its deleted rule
// stays deleted, its edited rule keeps the edit), and the two sets share no
// metric, so nothing is duplicated. A second start adds nothing.
func TestUpgradedPhase1DatabaseGetsV2RulesOnce(t *testing.T) {
	ctx := context.Background()
	st, clk := openPhase1DB(t, phase1Defaults...)
	for i := 0; i < 2; i++ { // two starts of the hub
		NewEngine(st, nil, nil, nil, clk, "").tick(ctx)
	}

	rules, err := st.ListAlertRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 4+len(seedRulesV2())+len(seedRulesV3())+len(seedRulesV4()) {
		t.Fatalf("%d rules, want the 4 phase-1 rules plus %d v0.3, %d router and %d container rules",
			len(rules), len(seedRulesV2()), len(seedRulesV3()), len(seedRulesV4()))
	}
	type key struct{ kind, metric, severity string }
	seen := map[key]int{}
	for _, r := range rules {
		seen[key{r.Kind, r.Metric, r.Severity}]++
		if r.ID <= 4 && r.CreatedAt != 1 {
			t.Errorf("phase-1 rule %d was rewritten: %+v", r.ID, r)
		}
		if r.Name == "High CPU usage" && r.Threshold != 95 {
			t.Errorf("edited phase-1 rule was overwritten: %+v", r)
		}
		if r.Name == "Probe failed" {
			t.Error("deleted phase-1 rule was restored")
		}
	}
	for k, n := range seen {
		if n > 1 {
			t.Errorf("%d rules for %+v, want at most 1", n, k)
		}
	}
	if n := countV2Rules(t, st, `created_at = ?`, clk.Now().UnixMilli()); n != len(seedRulesV2()) {
		t.Errorf("%d v0.3 rules seeded, want %d", n, len(seedRulesV2()))
	}
}

// A phase-1 user who deleted every default rule still gets the v0.3 rules
// (they are new, not a restore), but not the phase-1 rules back.
func TestUpgradedPhase1DatabaseWithoutRulesGetsOnlyV2Rules(t *testing.T) {
	ctx := context.Background()
	st, clk := openPhase1DB(t, `INSERT INTO settings (key, value) VALUES ('alert.defaults_seeded', '1')`)
	NewEngine(st, nil, nil, nil, clk, "").tick(ctx)
	rules, err := st.ListAlertRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != len(seedRulesV2())+len(seedRulesV3())+len(seedRulesV4()) || countV2Rules(t, st, "") != len(seedRulesV2()) {
		t.Fatalf("%d rules, want only the %d v0.3, %d router and %d container rules",
			len(rules), len(seedRulesV2()), len(seedRulesV3()), len(seedRulesV4()))
	}
}

// A failing v0.3 seed leaves nothing behind (one transaction, no marker).
// It does not fail load: the engine is loaded and the seed is retried on
// later passes until it succeeds.
func TestLoadRetriesAFailedV2Seed(t *testing.T) {
	ctx := context.Background()
	st, clk := newP2Store(t)
	p2ExecSQL(t, st, `CREATE TRIGGER fail_seed BEFORE INSERT ON alert_rules
		WHEN NEW.metric = 'smart.health' BEGIN SELECT RAISE(ABORT, 'disk busy'); END`)
	eng := NewEngine(st, nil, nil, nil, clk, "")

	if err := eng.load(ctx); err != nil {
		t.Fatalf("load failed because of the v0.3 seed: %v", err)
	}
	if !eng.loaded {
		t.Fatal("engine not marked loaded")
	}
	if err := eng.seedV2(ctx); err == nil {
		t.Fatal("seedV2 succeeded although the v0.3 seed failed")
	}
	if eng.seededV2 {
		t.Fatal("engine marked seeded after a failed seed")
	}
	if n := countV2Rules(t, st, ""); n != 0 {
		t.Fatalf("%d v0.3 rules left by the failed seed, want 0", n)
	}
	if _, ok, _ := st.GetSetting(ctx, seedRulesV2Key); ok {
		t.Fatal("marker written by the failed seed")
	}

	p2ExecSQL(t, st, `DROP TRIGGER fail_seed`)
	if err := eng.seedV2(ctx); err != nil {
		t.Fatal(err)
	}
	if n := countV2Rules(t, st, ""); n != len(seedRulesV2()) {
		t.Fatalf("%d v0.3 rules after the retry, want %d", n, len(seedRulesV2()))
	}
}

// A v0.3 seed that keeps failing must not stop alerting: offline and metric
// alerts still fire on every pass. Once the cause is gone, the seed lands on
// a later pass, exactly once.
func TestFailingV2SeedDoesNotStopEvaluation(t *testing.T) {
	ctx := context.Background()
	e := newEngEnv(t)
	e.exec(`CREATE TRIGGER fail_seed BEFORE INSERT ON alert_rules
		WHEN NEW.metric = 'smart.health' BEGIN SELECT RAISE(ABORT, 'disk busy'); END`)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Device offline", Kind: "offline", Label: "*", Threshold: 60})
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Threshold: 90})
	cpuDev := e.device("web-2", "")

	e.clk.Advance(startupGrace + time.Minute)
	e.setLastSeen(dev, e.clk.Now().Add(-10*time.Minute).UnixMilli())
	e.setLastSeen(cpuDev, e.clk.Now().UnixMilli())
	e.sample(cpuDev, "cpu.usage", "", 97)
	e.eng.tick(ctx)

	kinds := map[string]int64{}
	for _, a := range e.firing() {
		kinds[a.Kind] = a.DeviceID
	}
	if kinds["offline"] != dev || kinds["metric"] != cpuDev {
		t.Fatalf("firing alerts by kind = %v, want offline on %d and metric on %d", kinds, dev, cpuDev)
	}
	if n := countV2Rules(t, e.st, ""); n != 0 {
		t.Fatalf("%d v0.3 rules while the seed fails, want 0", n)
	}

	e.exec(`DROP TRIGGER fail_seed`)
	e.clk.Advance(evalInterval)
	e.eng.tick(ctx)
	if n := countV2Rules(t, e.st, ""); n != len(seedRulesV2()) {
		t.Fatalf("%d v0.3 rules once the seed can succeed, want %d", n, len(seedRulesV2()))
	}
	// Exactly once: later passes neither seed again nor restore deleted rules.
	e.exec(`DELETE FROM alert_rules WHERE metric = 'smart.health'`)
	e.clk.Advance(evalInterval)
	e.eng.tick(ctx)
	if n := countV2Rules(t, e.st, ""); n != len(seedRulesV2())-1 {
		t.Fatalf("%d v0.3 rules after a later pass, want %d", n, len(seedRulesV2())-1)
	}
}
