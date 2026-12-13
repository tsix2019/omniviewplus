package alert

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func newSeedV3Store(t *testing.T) (*store.Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func seedV3Exec(t *testing.T, st *store.Store, q string, args ...any) {
	t.Helper()
	if err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	}); err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func countRouterRules(t *testing.T, st *store.Store, where string, args ...any) int {
	t.Helper()
	q := `SELECT COUNT(*) FROM alert_rules WHERE metric IN ('wan.up','wan.loss_pct')`
	if where != "" {
		q += " AND " + where
	}
	var n int
	if err := st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSeedRulesV3InsertsOnce(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	for i := 0; i < 2; i++ {
		if err := SeedRulesV3(ctx, st, clk); err != nil {
			t.Fatal(err)
		}
	}
	if n := countRouterRules(t, st, ""); n != 2 {
		t.Fatalf("%d router rules, want 2", n)
	}
	if n := countRouterRules(t, st, `scope_type = 'global' AND scope_value = '' AND kind = 'metric' AND label = '*'
		AND recover_threshold IS NULL AND repeat_sec = 1800 AND channel_ids = '[]' AND enabled = 1 AND created_at = ?`,
		clk.Now().UnixMilli()); n != 2 {
		t.Fatalf("%d rules have the common column values, want 2", n)
	}
	type row struct {
		op        string
		threshold float64
		duration  int
		severity  string
	}
	for metric, want := range map[string]row{
		"wan.up":       {"<", 1, 60, "critical"},
		"wan.loss_pct": {">", 20, 120, "warning"},
	} {
		var got row
		if err := st.Reader().QueryRow(`SELECT op, threshold, duration_sec, severity FROM alert_rules WHERE metric = ?`, metric).
			Scan(&got.op, &got.threshold, &got.duration, &got.severity); err != nil {
			t.Fatalf("%s: %v", metric, err)
		}
		if got != want {
			t.Errorf("%s: got %+v, want %+v", metric, got, want)
		}
	}
	if v, ok, err := st.GetSetting(ctx, "seed.rules.v3"); err != nil || !ok || v == "" {
		t.Fatalf("marker = (%q, %v, %v)", v, ok, err)
	}
}

func TestSeedRulesV3NeverRestoresUserChanges(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	if err := SeedRulesV3(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	seedV3Exec(t, st, `UPDATE alert_rules SET threshold = 50, enabled = 0 WHERE metric = 'wan.loss_pct'`)
	seedV3Exec(t, st, `DELETE FROM alert_rules WHERE metric = 'wan.up'`)
	if err := SeedRulesV3(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if n := countRouterRules(t, st, ""); n != 1 {
		t.Fatalf("%d rules after re-seed, want 1 (the deleted rule stays deleted)", n)
	}
	if n := countRouterRules(t, st, `metric = 'wan.loss_pct' AND threshold = 50 AND enabled = 0`); n != 1 {
		t.Fatal("the edited rule was overwritten")
	}
}

func TestSeedRulesV3SkipsMetricsTheUserAlreadyCovers(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	seedV3Exec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, op, threshold, created_at)
		VALUES ('my wan', 'global', 'metric', 'wan.up', '<', 1, 1)`)
	seedV3Exec(t, st, `INSERT INTO alert_rules (name, scope_type, scope_value, kind, metric, threshold, created_at)
		VALUES ('one router', 'device', '7', 'metric', 'wan.loss_pct', 5, 1)`)
	if err := SeedRulesV3(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if n := countRouterRules(t, st, `metric = 'wan.up'`); n != 1 {
		t.Errorf("%d wan.up rules, want only the user's", n)
	}
	if n := countRouterRules(t, st, `metric = 'wan.loss_pct' AND scope_type = 'global'`); n != 1 {
		t.Errorf("%d global wan.loss_pct rules, want 1 seeded (a device rule does not cover it)", n)
	}
}

func TestSeedRulesV3NamesFollowInstallLocale(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	seedV3Exec(t, st, `INSERT INTO settings (key, value) VALUES (?, 'zh-CN')`, installLocaleKey)
	if err := SeedRulesV3(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	for metric, want := range map[string]string{"wan.up": "WAN 断开", "wan.loss_pct": "WAN 丢包率过高"} {
		var name string
		if err := st.Reader().QueryRow(`SELECT name FROM alert_rules WHERE metric = ?`, metric).Scan(&name); err != nil {
			t.Fatal(err)
		}
		if name != want {
			t.Errorf("%s named %q, want %q", metric, name, want)
		}
	}
}

// A failing v3 seed is retried by the next pass and does not break load.
func TestEngineSeedV3RetriesAfterFailure(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	seedV3Exec(t, st, `CREATE TRIGGER fail_v3 BEFORE INSERT ON alert_rules
		WHEN NEW.metric = 'wan.up' BEGIN SELECT RAISE(ABORT, 'busy'); END`)
	eng := NewEngine(st, nil, nil, nil, clk, "")
	if err := eng.load(ctx); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := eng.seedV3(ctx); err == nil {
		t.Fatal("seedV3 succeeded although the seed failed")
	}
	if eng.seededV3 {
		t.Fatal("marked seeded after a failure")
	}
	seedV3Exec(t, st, `DROP TRIGGER fail_v3`)
	if err := eng.seedV3(ctx); err != nil {
		t.Fatal(err)
	}
	if !eng.seededV3 || countRouterRules(t, st, "") != 2 {
		t.Fatal("retry did not seed")
	}
}

// Every seed set goes through seedOnce, which keeps a rule's own recovery
// threshold (p3-01 T11 M1: the v3 copy wrote NULL whatever the rule said).
func TestSeedOnceKeepsTheRecoveryThreshold(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	recoverAt := 15.0
	rules := []seedRule{
		{"WAN packet loss high", "wan.loss_pct", ">", 20, &recoverAt, 120, "warning"},
		{"WAN down", "wan.up", "<", 1, nil, 60, "critical"},
	}
	if err := seedOnce(ctx, st, clk, "seed.rules.test", rules); err != nil {
		t.Fatal(err)
	}
	if n := countRouterRules(t, st, `metric = 'wan.loss_pct' AND recover_threshold = 15`); n != 1 {
		t.Errorf("%d loss rules with recover_threshold 15, want 1", n)
	}
	if n := countRouterRules(t, st, `metric = 'wan.up' AND recover_threshold IS NULL`); n != 1 {
		t.Errorf("%d WAN down rules without a recovery threshold, want 1", n)
	}
	// The key decides "once": a second run inserts nothing.
	if err := seedOnce(ctx, st, clk, "seed.rules.test", rules); err != nil {
		t.Fatal(err)
	}
	if n := countRouterRules(t, st, ""); n != 2 {
		t.Errorf("%d rules after a second run, want 2", n)
	}
}
