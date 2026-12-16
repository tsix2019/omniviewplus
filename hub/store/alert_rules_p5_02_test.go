package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestAlertRuleDirectionBothRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.NewFake(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	r := store.AlertRule{Name: "CPU anomaly", ScopeType: "global", Kind: "anomaly", Metric: "cpu.usage", Label: "",
		Op: ">", Threshold: 3, DurationSec: 900, Severity: "warning", RepeatSec: 1800, Enabled: true, CreatedAt: 1, DirectionBoth: true}
	id, err := st.CreateAlertRule(ctx, &r)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := st.GetAlertRule(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != "anomaly" || !got.DirectionBoth || got.Threshold != 3 || got.DurationSec != 900 {
		t.Fatalf("round trip: %+v", got)
	}

	got.DirectionBoth, got.Op = false, "<"
	if err := st.UpdateAlertRule(ctx, got); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListAlertRules(ctx)
	if err != nil || len(list) != 1 || list[0].DirectionBoth || list[0].Op != "<" {
		t.Fatalf("after update: %v %+v", err, list)
	}
}
