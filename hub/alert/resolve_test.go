package alert

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestEffectiveRules(t *testing.T) {
	rules := []store.AlertRule{
		{ID: 1, ScopeType: "global", Kind: "metric", Metric: "cpu.usage", Threshold: 80, Severity: "warning", Enabled: true},
		{ID: 2, ScopeType: "global", Kind: "metric", Metric: "cpu.usage", Threshold: 90, Severity: "critical", Enabled: true},
		{ID: 3, ScopeType: "group", ScopeValue: "edge", Kind: "metric", Metric: "cpu.usage", Threshold: 70, Enabled: true},
		{ID: 4, ScopeType: "group", ScopeValue: "edge", Kind: "metric", Metric: "cpu.usage", Threshold: 85, Enabled: true},
		{ID: 5, ScopeType: "device", ScopeValue: "7", Kind: "metric", Metric: "cpu.usage", Threshold: 95, Enabled: true},
		{ID: 6, ScopeType: "global", Kind: "metric", Metric: "mem.usage", Threshold: 90, Enabled: true},
		{ID: 7, ScopeType: "global", Kind: "offline", Threshold: 90, Enabled: true},
		{ID: 8, ScopeType: "device", ScopeValue: "8", Kind: "offline", Threshold: 30, Enabled: false},
		{ID: 9, ScopeType: "global", Kind: "offline", Threshold: 60, Enabled: true},
		{ID: 10, ScopeType: "global", Kind: "probe", Threshold: 3, Enabled: false},
		{ID: 11, ScopeType: "device", ScopeValue: "12", Kind: "metric", Metric: "cpu.usage", Threshold: 50, Enabled: false},
	}
	cases := []struct {
		name string
		dev  store.Device
		want map[string][]int64 // kind/metric -> rule ids, ascending
	}{
		{"a device rule overrides every group and global rule of the metric", store.Device{ID: 7, Group: "edge"},
			map[string][]int64{"metric/cpu.usage": {5}, "metric/mem.usage": {6}, "offline/": {7, 9}}},
		{"all group rules apply and override the global ones", store.Device{ID: 9, Group: "edge"},
			map[string][]int64{"metric/cpu.usage": {3, 4}, "metric/mem.usage": {6}, "offline/": {7, 9}}},
		{"all global rules of one metric apply together", store.Device{ID: 10, Group: "core"},
			map[string][]int64{"metric/cpu.usage": {1, 2}, "metric/mem.usage": {6}, "offline/": {7, 9}}},
		{"a disabled device rule overrides nothing", store.Device{ID: 8},
			map[string][]int64{"metric/cpu.usage": {1, 2}, "metric/mem.usage": {6}, "offline/": {7, 9}}},
		{"a disabled device rule does not hide the group rules", store.Device{ID: 12, Group: "edge"},
			map[string][]int64{"metric/cpu.usage": {3, 4}, "metric/mem.usage": {6}, "offline/": {7, 9}}},
		{"an empty group matches no group rule", store.Device{ID: 11, Group: ""},
			map[string][]int64{"metric/cpu.usage": {1, 2}, "metric/mem.usage": {6}, "offline/": {7, 9}}},
	}
	for _, c := range cases {
		got := map[string][]int64{}
		var lastID int64
		for _, r := range effectiveRules(rules, &c.dev) {
			if r.ID <= lastID {
				t.Errorf("%s: result not sorted by id", c.name)
			}
			lastID = r.ID
			k := r.Kind + "/" + r.Metric
			got[k] = append(got[k], r.ID)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %v\nwant %v", c.name, got, c.want)
		}
	}
	if got := effectiveRules(nil, &store.Device{ID: 1}); len(got) != 0 {
		t.Errorf("no rules: got %v", got)
	}
}

func TestSilenced(t *testing.T) {
	dev := store.Device{ID: 7, Group: "edge"}
	cases := []struct {
		name string
		s    store.Silence
		now  int64
		want bool
	}{
		{"global active", store.Silence{ScopeType: "global", StartsAt: 100, EndsAt: 200}, 150, true},
		{"starts inclusive", store.Silence{ScopeType: "global", StartsAt: 100, EndsAt: 200}, 100, true},
		{"ends exclusive", store.Silence{ScopeType: "global", StartsAt: 100, EndsAt: 200}, 200, false},
		{"not started", store.Silence{ScopeType: "global", StartsAt: 100, EndsAt: 200}, 99, false},
		{"group match", store.Silence{ScopeType: "group", ScopeValue: "edge", StartsAt: 100, EndsAt: 200}, 150, true},
		{"group mismatch", store.Silence{ScopeType: "group", ScopeValue: "core", StartsAt: 100, EndsAt: 200}, 150, false},
		{"device match", store.Silence{ScopeType: "device", ScopeValue: "7", StartsAt: 100, EndsAt: 200}, 150, true},
		{"device mismatch", store.Silence{ScopeType: "device", ScopeValue: "70", StartsAt: 100, EndsAt: 200}, 150, false},
	}
	for _, c := range cases {
		if got := silenced([]store.Silence{c.s}, &dev, 0, time.UnixMilli(c.now)); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	if silenced(nil, &dev, 0, time.UnixMilli(150)) {
		t.Error("no silences must mean not silenced")
	}
}

func TestSeedDefaultRules(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.NewFake(time.UnixMilli(1_800_000_000_000)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := seedDefaultRules(ctx, st, 1000); err != nil {
		t.Fatalf("seed: %v", err)
	}
	rules, _ := st.ListAlertRules(ctx)
	if len(rules) != 5 {
		t.Fatalf("seeded %d rules, want 5", len(rules))
	}
	byName := map[string]store.AlertRule{}
	for _, r := range rules {
		if r.ScopeType != "global" || !r.Enabled || r.RepeatSec != 1800 || len(r.ChannelIDs) != 0 || r.CreatedAt != 1000 {
			t.Errorf("unexpected common fields: %+v", r)
		}
		byName[r.Name] = r
	}
	off := byName["Device offline"]
	if off.Kind != "offline" || off.Threshold != 90 || off.Severity != "critical" || off.DurationSec != 0 {
		t.Errorf("offline rule: %+v", off)
	}
	cpu := byName["High CPU usage"]
	if cpu.Kind != "metric" || cpu.Metric != "cpu.usage" || cpu.Label != "" || cpu.Op != ">" || cpu.Threshold != 90 ||
		cpu.RecoverThreshold == nil || *cpu.RecoverThreshold != 80 || cpu.DurationSec != 300 || cpu.Severity != "warning" {
		t.Errorf("cpu rule: %+v", cpu)
	}
	mem := byName["High memory usage"]
	if mem.Metric != "mem.usage" || mem.Threshold != 90 || mem.RecoverThreshold == nil || *mem.RecoverThreshold != 85 || mem.DurationSec != 300 {
		t.Errorf("mem rule: %+v", mem)
	}
	disk := byName["Disk almost full"]
	if disk.Metric != "disk.usage" || disk.Label != "*" || disk.Threshold != 90 || disk.RecoverThreshold == nil || *disk.RecoverThreshold != 88 || disk.DurationSec != 60 {
		t.Errorf("disk rule: %+v", disk)
	}
	probe := byName["Probe failed"]
	if probe.Kind != "probe" || probe.Threshold != 3 {
		t.Errorf("probe rule: %+v", probe)
	}

	// Seeding is one-shot: deleted defaults stay deleted.
	for _, r := range rules {
		if err := st.DeleteAlertRule(ctx, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := seedDefaultRules(ctx, st, 2000); err != nil {
		t.Fatal(err)
	}
	if rules, _ := st.ListAlertRules(ctx); len(rules) != 0 {
		t.Fatalf("defaults were re-seeded: %d rules", len(rules))
	}
}

func openSeedStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clock.NewFake(time.UnixMilli(1_800_000_000_000)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// A crash after the rules were inserted but before the flag was set must not
// produce a second set on the next start.
func TestSeedDefaultRulesAfterCrashBeforeFlag(t *testing.T) {
	ctx := context.Background()
	st := openSeedStore(t)
	for _, r := range defaultRules(1000) {
		if _, err := st.CreateAlertRule(ctx, &r); err != nil {
			t.Fatal(err)
		}
	}
	if err := seedDefaultRules(ctx, st, 2000); err != nil {
		t.Fatal(err)
	}
	if rules, _ := st.ListAlertRules(ctx); len(rules) != 5 {
		t.Fatalf("got %d rules after restart, want 5", len(rules))
	}
	if _, ok, _ := st.GetSetting(ctx, seededSettingKey); !ok {
		t.Error("flag not set after restart")
	}
}

func TestSeedDefaultRulesPropagatesListError(t *testing.T) {
	ctx := context.Background()
	st := openSeedStore(t)
	if _, err := st.CreateAlertRule(ctx, &defaultRules(1000)[0]); err != nil {
		t.Fatal(err)
	}
	err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE alert_rules SET channel_ids='not json'`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := seedDefaultRules(ctx, st, 2000); err == nil {
		t.Fatal("want error from corrupt rule")
	}
	if _, ok, _ := st.GetSetting(ctx, seededSettingKey); ok {
		t.Error("flag must not be set on error")
	}
}
