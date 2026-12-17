package alert

import (
	"bytes"
	"context"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestSeedNamesComplete(t *testing.T) {
	seeds := map[string]bool{}
	for _, r := range defaultRules(0) {
		seeds[r.Name] = true
	}
	for _, r := range seedRulesV2() {
		seeds[r.name] = true
	}
	for _, r := range seedRulesV3() {
		seeds[r.name] = true
	}
	for _, r := range seedRulesV4() {
		seeds[r.name] = true
	}
	for name := range seeds {
		if seedNames[name] == "" {
			t.Errorf("seed %q has no zh-CN name in seedNames", name)
		}
	}
	for name := range seedNames {
		if !seeds[name] {
			t.Errorf("seedNames lists %q, which is no seed", name)
		}
	}
}

func TestSeedName(t *testing.T) {
	if got := SeedName("High CPU usage", "zh-CN"); got != "CPU 使用率过高" {
		t.Errorf("zh-CN: %q", got)
	}
	if got := SeedName("High CPU usage", "en"); got != "High CPU usage" {
		t.Errorf("en: %q", got)
	}
	if got := SeedName("My rule", "zh-CN"); got != "My rule" {
		t.Errorf("not a seed: %q", got)
	}
}

func setting(t *testing.T, st *store.Store, key string) (string, bool) {
	t.Helper()
	v, ok, err := st.GetSetting(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	return v, ok
}

func (e *engEnv) user(name, role, locale string) int64 {
	e.t.Helper()
	ctx := context.Background()
	id, err := e.st.CreateUser(ctx, name, "hash", role, false, 1)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.SetUserLocale(ctx, id, locale); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func TestInstallLocaleFromFirstAdmin(t *testing.T) {
	e := newEngEnv(t)
	ctx := context.Background()
	e.user("viewer", "viewer", "en")
	first := e.user("root", "admin", "zh-CN")
	e.user("other", "admin", "en")
	loc, ok, err := installLocale(ctx, e.st)
	if err != nil || !ok || loc != "zh-CN" {
		t.Fatalf("installLocale: %q, %v, %v", loc, ok, err)
	}
	if v, _ := setting(t, e.st, installLocaleKey); v != "zh-CN" {
		t.Fatalf("%s = %q", installLocaleKey, v)
	}
	// Fixed once written: the admin's own language may change later.
	if err := e.st.SetUserLocale(ctx, first, "en"); err != nil {
		t.Fatal(err)
	}
	if loc, ok, err := installLocale(ctx, e.st); err != nil || !ok || loc != "zh-CN" {
		t.Fatalf("after the admin switched: %q, %v, %v", loc, ok, err)
	}
}

func TestInstallLocaleEmptyMeansEn(t *testing.T) {
	for _, userLoc := range []string{"", "fr"} {
		e := newEngEnv(t)
		e.user("root", "admin", userLoc)
		loc, ok, err := installLocale(context.Background(), e.st)
		if err != nil || !ok || loc != "en" {
			t.Fatalf("user locale %q: %q, %v, %v", userLoc, loc, ok, err)
		}
		if v, _ := setting(t, e.st, installLocaleKey); v != "en" {
			t.Fatalf("user locale %q: %s = %q", userLoc, installLocaleKey, v)
		}
	}
}

func TestInstallLocaleNoUsers(t *testing.T) {
	e := newEngEnv(t)
	loc, ok, err := installLocale(context.Background(), e.st)
	if err != nil || ok || loc != "" {
		t.Fatalf("installLocale: %q, %v, %v", loc, ok, err)
	}
	if _, ok := setting(t, e.st, installLocaleKey); ok {
		t.Fatalf("%s written without users", installLocaleKey)
	}
}

// seedAll writes both seed sets, as on a fresh database.
func (e *engEnv) seedAll() {
	e.t.Helper()
	ctx := context.Background()
	if err := seedDefaultRules(ctx, e.st, e.clk.Now().UnixMilli()); err != nil {
		e.t.Fatal(err)
	}
	if err := SeedRulesV2(ctx, e.st, e.clk); err != nil {
		e.t.Fatal(err)
	}
}

// ruleNames returns the rule names by id.
func (e *engEnv) ruleNames() map[int64]string {
	e.t.Helper()
	rules, err := e.st.ListAlertRules(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[int64]string{}
	for _, r := range rules {
		out[r.ID] = r.Name
	}
	return out
}

func (e *engEnv) ruleByName(name string) store.AlertRule {
	e.t.Helper()
	rules, err := e.st.ListAlertRules(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	for _, r := range rules {
		if r.Name == name {
			return r
		}
	}
	e.t.Fatalf("no rule named %q", name)
	return store.AlertRule{}
}

func TestLocalizeSeedsRenamesOnlyUntouched(t *testing.T) {
	e := newEngEnv(t)
	ctx := context.Background()
	e.seedAll()

	cpu := e.ruleByName("High CPU usage")
	cpu.Threshold = 95 // edited threshold
	disk := e.ruleByName("Disk almost full")
	disk.Name = "Disks" // edited name
	for _, r := range []*store.AlertRule{&cpu, &disk} {
		if err := e.st.UpdateAlertRule(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	// A user rule with a seed's name but another metric.
	userRule := e.rule(store.AlertRule{Name: "High memory usage", Kind: "metric", Metric: "swap.usage", Threshold: 90})
	before := e.ruleNames()

	if err := localizeSeeds(ctx, e.st, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	after := e.ruleNames()
	want := map[int64]string{}
	for id, name := range before {
		want[id] = name
		switch {
		case id == cpu.ID, id == disk.ID, id == userRule:
		case seedNames[name] != "":
			want[id] = seedNames[name]
		}
	}
	for id := range want {
		if after[id] != want[id] {
			t.Errorf("rule %d: %q, want %q", id, after[id], want[id])
		}
	}
	if after[cpu.ID] != "High CPU usage" || after[disk.ID] != "Disks" || after[userRule] != "High memory usage" {
		t.Fatalf("a modified or user rule was renamed: %v", after)
	}
	if got := e.ruleByName("设备离线"); got.Kind != "offline" {
		t.Fatalf("Device offline not renamed: %+v", got)
	}
	if v, _ := setting(t, e.st, seedLocalizedKey); v != "zh-CN" {
		t.Fatalf("%s = %q", seedLocalizedKey, v)
	}

	// Once only: a seed renamed back by the user stays as it is.
	off := e.ruleByName("设备离线")
	off.Name = "Device offline"
	if err := e.st.UpdateAlertRule(ctx, &off); err != nil {
		t.Fatal(err)
	}
	if err := localizeSeeds(ctx, e.st, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	if got := e.ruleNames()[off.ID]; got != "Device offline" {
		t.Fatalf("second run renamed again: %q", got)
	}
}

func TestLocalizeSeedsEnIsNoOp(t *testing.T) {
	e := newEngEnv(t)
	e.seedAll()
	before := e.ruleNames()
	if err := localizeSeeds(context.Background(), e.st, "en"); err != nil {
		t.Fatal(err)
	}
	after := e.ruleNames()
	for id, name := range before {
		if after[id] != name {
			t.Errorf("rule %d: %q, was %q", id, after[id], name)
		}
	}
	if v, _ := setting(t, e.st, seedLocalizedKey); v != "en" {
		t.Fatalf("%s = %q", seedLocalizedKey, v)
	}
}

func TestSeedRulesV2UsesInstallLocale(t *testing.T) {
	e := newEngEnv(t)
	ctx := context.Background()
	if err := e.st.SetSetting(ctx, installLocaleKey, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	if err := SeedRulesV2(ctx, e.st, e.clk); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, n := range e.ruleNames() {
		names = append(names, n)
	}
	sort.Strings(names)
	var want []string
	for _, r := range seedRulesV2() {
		want = append(want, seedNames[r.name])
	}
	sort.Strings(want)
	if strings.Join(names, "|") != strings.Join(want, "|") {
		t.Fatalf("names %q, want %q", names, want)
	}
}

func TestEngineLocalizesAfterSetup(t *testing.T) {
	e := newEngEnv(t)
	ctx := context.Background()
	e.eng.tick(ctx) // fresh database: English seeds, no user yet
	if e.ruleByName("High CPU usage").ID == 0 {
		t.Fatal("seed missing")
	}
	if _, ok := setting(t, e.st, installLocaleKey); ok {
		t.Fatalf("%s written before setup", installLocaleKey)
	}

	if _, err := e.st.CreateFirstAdmin(ctx, "root", "hash", "zh-CN", 1); err != nil {
		t.Fatal(err)
	}
	e.eng.tick(ctx)
	cpu := e.ruleByName("CPU 使用率过高")
	if cpu.Metric != "cpu.usage" {
		t.Fatalf("renamed rule: %+v", cpu)
	}

	dev := e.device("web-1", "")
	e.sample(dev, "cpu.usage", "", 95)
	e.eng.tick(ctx)
	e.clk.Advance(time.Duration(cpu.DurationSec) * time.Second)
	e.sample(dev, "cpu.usage", "", 96)
	e.eng.tick(ctx)
	firing := e.firing()
	if len(firing) != 1 || !strings.HasPrefix(firing[0].Title, "CPU 使用率过高: web-1") {
		t.Fatalf("firing: %+v", firing)
	}
}

// Renaming the seeds logs one Info line with the number of rules renamed;
// a later call, with the marker set, logs nothing.
func TestLocalizeSeedsLogsHowManyWereRenamed(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	e := newEngEnv(t)
	e.seedAll()
	ctx := context.Background()
	cpu := e.ruleByName("High CPU usage")
	cpu.Threshold = 95 // modified: keeps its name
	if err := e.st.UpdateAlertRule(ctx, &cpu); err != nil {
		t.Fatal(err)
	}
	before := e.ruleNames()
	if err := localizeSeeds(ctx, e.st, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	renamed := 0
	for id, name := range e.ruleNames() {
		if name != before[id] {
			renamed++
		}
	}
	if renamed != len(before)-1 {
		t.Fatalf("setup: %d of %d rules renamed", renamed, len(before))
	}
	if err := localizeSeeds(ctx, e.st, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "level=INFO") ||
		!strings.Contains(lines[0], "renamed="+strconv.Itoa(renamed)) || !strings.Contains(lines[0], "locale=zh-CN") {
		t.Fatalf("log %q; want one INFO line with renamed=%d and the locale", lines, renamed)
	}
}
