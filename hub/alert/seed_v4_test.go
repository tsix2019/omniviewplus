package alert

import (
	"context"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

const v4Metrics = `('container.crashed','container.restarts_recent','container.health')`

func countContainerRules(t *testing.T, st *store.Store, where string, args ...any) int {
	t.Helper()
	q := `SELECT COUNT(*) FROM alert_rules WHERE metric IN ` + v4Metrics
	if where != "" {
		q += " AND " + where
	}
	var n int
	if err := st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// containerRuleNames returns the names of the container rules by metric.
func containerRuleNames(t *testing.T, st *store.Store) map[string]string {
	t.Helper()
	rows, err := st.Reader().Query(`SELECT metric, name FROM alert_rules WHERE metric IN ` + v4Metrics)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var m, n string
		if err := rows.Scan(&m, &n); err != nil {
			t.Fatal(err)
		}
		out[m] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSeedRulesV4InsertsOnce(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	for i := 0; i < 2; i++ {
		if err := SeedRulesV4(ctx, st, clk); err != nil {
			t.Fatal(err)
		}
	}
	if n := countContainerRules(t, st, ""); n != 3 {
		t.Fatalf("%d container rules, want 3", n)
	}
	if n := countContainerRules(t, st, `scope_type = 'global' AND scope_value = '' AND kind = 'metric' AND label = '*'
		AND recover_threshold IS NULL AND repeat_sec = 1800 AND channel_ids = '[]' AND enabled = 1 AND created_at = ?`,
		clk.Now().UnixMilli()); n != 3 {
		t.Fatalf("%d rules have the common column values, want 3", n)
	}
	type row struct {
		name      string
		op        string
		threshold float64
		duration  int
		severity  string
	}
	for metric, want := range map[string]row{
		"container.crashed":         {"Container crashed", ">", 0, 60, "critical"},
		"container.restarts_recent": {"Container restarting repeatedly", ">", 2, 0, "warning"},
		"container.health":          {"Container unhealthy", "<", 1, 60, "warning"},
	} {
		var got row
		if err := st.Reader().QueryRow(`SELECT name, op, threshold, duration_sec, severity FROM alert_rules WHERE metric = ?`, metric).
			Scan(&got.name, &got.op, &got.threshold, &got.duration, &got.severity); err != nil {
			t.Fatalf("%s: %v", metric, err)
		}
		if got != want {
			t.Errorf("%s: got %+v, want %+v", metric, got, want)
		}
	}
	if v, ok, err := st.GetSetting(ctx, "seed.rules.v4"); err != nil || !ok || v == "" {
		t.Fatalf("marker = (%q, %v, %v)", v, ok, err)
	}
}

func TestSeedRulesV4NeverRestoresUserChanges(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	if err := SeedRulesV4(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	seedV3Exec(t, st, `UPDATE alert_rules SET threshold = 5, enabled = 0 WHERE metric = 'container.restarts_recent'`)
	seedV3Exec(t, st, `DELETE FROM alert_rules WHERE metric = 'container.health'`)
	if err := SeedRulesV4(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if n := countContainerRules(t, st, ""); n != 2 {
		t.Fatalf("%d rules after re-seed, want 2 (the deleted rule stays deleted)", n)
	}
	if n := countContainerRules(t, st, `metric = 'container.restarts_recent' AND threshold = 5 AND enabled = 0`); n != 1 {
		t.Fatal("the edited rule was overwritten")
	}
}

func TestSeedRulesV4SkipsMetricsTheUserAlreadyCovers(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	seedV3Exec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, label, op, threshold, created_at)
		VALUES ('my crash rule', 'global', 'metric', 'container.crashed', 'db', '>', 0, 1)`)
	seedV3Exec(t, st, `INSERT INTO alert_rules (name, scope_type, scope_value, kind, metric, threshold, created_at)
		VALUES ('one host', 'device', '7', 'metric', 'container.health', 1, 1)`)
	if err := SeedRulesV4(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if n := countContainerRules(t, st, `metric = 'container.crashed'`); n != 1 {
		t.Errorf("%d container.crashed rules, want only the user's", n)
	}
	if n := countContainerRules(t, st, `metric = 'container.health' AND scope_type = 'global'`); n != 1 {
		t.Errorf("%d global container.health rules, want 1 seeded (a device rule does not cover it)", n)
	}
	if n := countContainerRules(t, st, `metric = 'container.restarts_recent'`); n != 1 {
		t.Errorf("%d container.restarts_recent rules, want 1 seeded", n)
	}
}

func TestSeedRulesV4NamesFollowInstallLocale(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	seedV3Exec(t, st, `INSERT INTO settings (key, value) VALUES (?, 'zh-CN')`, installLocaleKey)
	if err := SeedRulesV4(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"container.crashed": "容器异常退出", "container.restarts_recent": "容器频繁重启", "container.health": "容器健康检查失败",
	}
	if got := containerRuleNames(t, st); len(got) != 3 || got["container.crashed"] != want["container.crashed"] ||
		got["container.restarts_recent"] != want["container.restarts_recent"] || got["container.health"] != want["container.health"] {
		t.Fatalf("names %v, want %v", got, want)
	}
}

// Acceptance 4 (phase 6): a v0.7 database, whose default rules were written
// and named in Chinese long ago, gets the container rules exactly once, in
// that language, and a rule deleted or edited afterwards stays that way.
func TestUpgradedDatabaseGetsV4RulesOnce(t *testing.T) {
	ctx := context.Background()
	st, clk := openPhase1DB(t, phase1Defaults...)
	if err := SeedRulesV2(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if err := SeedRulesV3(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	seedV3Exec(t, st, `INSERT INTO settings (key, value) VALUES (?, 'zh-CN'), (?, 'zh-CN')`, installLocaleKey, seedLocalizedKey)
	before := countContainerRules(t, st, "")
	if before != 0 {
		t.Fatalf("%d container rules before the upgrade", before)
	}

	for i := 0; i < 2; i++ { // two starts of the upgraded hub
		NewEngine(st, nil, nil, nil, clk, "").tick(ctx)
	}
	if n := countContainerRules(t, st, ""); n != 3 {
		t.Fatalf("%d container rules after two starts, want 3", n)
	}
	if got := containerRuleNames(t, st); got["container.crashed"] != "容器异常退出" || got["container.health"] != "容器健康检查失败" {
		t.Fatalf("names %v, want the install language", got)
	}

	seedV3Exec(t, st, `DELETE FROM alert_rules WHERE metric = 'container.crashed'`)
	seedV3Exec(t, st, `UPDATE alert_rules SET threshold = 4 WHERE metric = 'container.restarts_recent'`)
	NewEngine(st, nil, nil, nil, clk, "").tick(ctx)
	if n := countContainerRules(t, st, ""); n != 2 {
		t.Fatalf("%d container rules after a third start, want 2 (the deleted one stays deleted)", n)
	}
	if n := countContainerRules(t, st, `metric = 'container.restarts_recent' AND threshold = 4`); n != 1 {
		t.Fatal("the edited rule was overwritten")
	}
}

// Seeded in English before the install language was known, the container
// rules are renamed with the others once it is (D39).
func TestLocalizeSeedsRenamesContainerRules(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	if err := SeedRulesV4(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if got := containerRuleNames(t, st)["container.health"]; got != "Container unhealthy" {
		t.Fatalf("seeded as %q before the language is known", got)
	}
	if err := localizeSeeds(ctx, st, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	if got := containerRuleNames(t, st); got["container.crashed"] != "容器异常退出" ||
		got["container.restarts_recent"] != "容器频繁重启" || got["container.health"] != "容器健康检查失败" {
		t.Fatalf("names after localizing: %v", got)
	}
}

// A failing v4 seed is retried by the next pass and does not break load.
func TestEngineSeedV4RetriesAfterFailure(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	seedV3Exec(t, st, `CREATE TRIGGER fail_v4 BEFORE INSERT ON alert_rules
		WHEN NEW.metric = 'container.crashed' BEGIN SELECT RAISE(ABORT, 'busy'); END`)
	eng := NewEngine(st, nil, nil, nil, clk, "")
	if err := eng.load(ctx); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := eng.seedV4(ctx); err == nil {
		t.Fatal("seedV4 succeeded although the seed failed")
	}
	if eng.seededV4 || countContainerRules(t, st, "") != 0 {
		t.Fatal("marked seeded, or rules left behind, after a failure")
	}
	seedV3Exec(t, st, `DROP TRIGGER fail_v4`)
	if err := eng.seedV4(ctx); err != nil {
		t.Fatal(err)
	}
	if !eng.seededV4 || countContainerRules(t, st, "") != 3 {
		t.Fatal("retry did not seed")
	}
}

// containerFiring returns the severity of each firing container alert by metric.
func containerFiring(e *engEnv) map[string]string {
	e.t.Helper()
	rows, err := e.st.Reader().Query(`SELECT r.metric, a.severity FROM alerts a JOIN alert_rules r ON r.id = a.rule_id
		WHERE a.resolved_at IS NULL AND r.metric IN ` + v4Metrics)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var m, sev string
		if err := rows.Scan(&m, &sev); err != nil {
			e.t.Fatal(err)
		}
		out[m] = sev
	}
	return out
}

// Acceptance 1-3 (phase 6), on the hub's side: with the agent and the engine
// both at 10 seconds, "Container crashed" fires 60 s after the first value of
// 1 (so within about 70 s of the exit) and resolves once the container runs
// again; "Container restarting repeatedly" fires at the third restart within
// 10 minutes and resolves when the count drops; "Container unhealthy" fires
// after 60 s and resolves when the check passes again.
func TestContainerDefaultRulesFireAndRecover(t *testing.T) {
	e := newEngEnv(t)
	if err := SeedRulesV4(context.Background(), e.st, e.clk); err != nil {
		t.Fatal(err)
	}
	dev := e.device("nas", "")
	type step struct {
		crashed, restarts, health float64
		want                      map[string]string // firing container alerts after this step
	}
	none := map[string]string{}
	crash := map[string]string{"container.crashed": "critical"}
	steps := []step{
		{0, 0, 1, none},
		{1, 0, 1, none},  // the container exits with code 1: pending
		{1, 0, 1, none},  // 10 s
		{1, 0, 1, none},  // 20 s
		{1, 0, 1, none},  // 30 s
		{1, 0, 1, none},  // 40 s
		{1, 0, 1, none},  // 50 s
		{1, 0, 1, crash}, // 60 s: fires
		{0, 0, 1, none},  // running again: resolved
		{0, 1, 1, none},
		{0, 2, 1, none},
		{0, 3, 1, map[string]string{"container.restarts_recent": "warning"}}, // the third restart: no duration
		{0, 1, 1, none}, // older restarts left the window
		{0, 0, 0, none}, // unhealthy: pending
		{0, 0, 0, none},
		{0, 0, 0, none},
		{0, 0, 0, none},
		{0, 0, 0, none},
		{0, 0, 0, none},
		{0, 0, 0, map[string]string{"container.health": "warning"}}, // 60 s
		{0, 0, 1, none}, // healthy again
	}
	for i, s := range steps {
		if i > 0 {
			e.clk.Advance(10 * time.Second)
		}
		e.sample(dev, "container.crashed", "web", s.crashed)
		e.sample(dev, "container.restarts_recent", "web", s.restarts)
		e.sample(dev, "container.health", "web", s.health)
		e.tick()
		got := containerFiring(e)
		if len(got) != len(s.want) {
			t.Fatalf("step %d: firing %v, want %v", i, got, s.want)
		}
		for m, sev := range s.want {
			if got[m] != sev {
				t.Fatalf("step %d: firing %v, want %v", i, got, s.want)
			}
		}
	}
	if all := e.all(); len(all) != 3 {
		t.Fatalf("%d alerts in the history, want 3", len(all))
	}
}
