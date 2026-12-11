package store

import (
	"context"
	"reflect"
	"testing"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func addProbe(t *testing.T, st *Store, dev int64, name string, enabled bool) int64 {
	t.Helper()
	mustExec(t, st, `INSERT INTO probes(device_id, name, kind, target, interval_sec, timeout_sec, expect,
		expect_status, severity, enabled, created_at)
		VALUES(?, ?, 'http', 'http://localhost/', 30, 5, 'ok', 204, 'critical', ?, ?)`, dev, name, enabled, t0)
	return queryInt(t, st, `SELECT id FROM probes WHERE name = ?`, name)
}

func TestListProbes(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	a, b := mustDevice(t, st, "a"), mustDevice(t, st, "b")
	p1 := addProbe(t, st, a, "p1", true)
	addProbe(t, st, a, "p2", false)
	addProbe(t, st, b, "p3", true)

	all, err := st.ListProbes(ctx, 0)
	if err != nil || len(all) != 3 {
		t.Fatalf("ListProbes(0) = %d probes, %v", len(all), err)
	}
	mine, err := st.ListProbes(ctx, a)
	if err != nil || len(mine) != 2 {
		t.Fatalf("ListProbes(a) = %d probes, %v", len(mine), err)
	}
	want := Probe{ID: p1, DeviceID: a, Name: "p1", Kind: "http", Target: "http://localhost/",
		IntervalSec: 30, TimeoutSec: 5, Expect: "ok", ExpectStatus: 204, Severity: "critical", Enabled: true,
		Runner: "agent", CreatedAt: t0}
	if !reflect.DeepEqual(mine[0], want) {
		t.Fatalf("probe = %+v, want %+v", mine[0], want)
	}
	if mine[1].Enabled {
		t.Fatal("p2 must be disabled")
	}
}

func TestAppendProbeResults(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	a, b := mustDevice(t, st, "a"), mustDevice(t, st, "b")
	p1 := addProbe(t, st, a, "p1", true)
	p2 := addProbe(t, st, b, "p2", true)

	recv := t0 + 100000
	st.AppendProbeResults(a, []*ovpv1.ProbeResult{
		{ProbeId: p1, CheckedAtMs: 1000, Ok: false, Detail: "timeout"},
		{ProbeId: p1, CheckedAtMs: 11000, Ok: true, LatencyMs: 12},
		{ProbeId: p2, CheckedAtMs: 11000, Ok: true, LatencyMs: 1}, // not a's probe
	}, recv, 5000)
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ?`, p2); n != 0 {
		t.Fatal("a device must not be able to write results for another device's probe")
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ?`, p1); n != 2 {
		t.Fatalf("results for p1 = %d, want 2", n)
	}
	// The newest result lands at recv-age; the older one keeps its 10 s distance.
	if n := queryInt(t, st, `SELECT ok FROM probe_results_raw WHERE probe_id = ? AND ts = ?`, p1, t0+95000); n != 1 {
		t.Fatal("newest result missing at recv-age")
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ? AND ts = ? AND ok = 0 AND detail = 'timeout'`, p1, t0+85000); n != 1 {
		t.Fatal("older result missing 10 s earlier")
	}

	probes, _ := st.ListProbes(ctx, 0)
	if probes[0].LastOK == nil || !*probes[0].LastOK || probes[0].LastCheckedAt != t0+95000 {
		t.Fatalf("p1 state = %+v", probes[0])
	}
	if probes[1].LastOK != nil || probes[1].LastCheckedAt != 0 {
		t.Fatalf("p2 state must be untouched: %+v", probes[1])
	}
}

func TestNormalizeProbeTimesIsIdempotent(t *testing.T) {
	rs := []*ovpv1.ProbeResult{{ProbeId: 1, CheckedAtMs: 1000}, {ProbeId: 1, CheckedAtMs: 11000}}
	for round := 0; round < 2; round++ {
		NormalizeProbeTimes(rs, t0+100000, 5000)
		if rs[0].CheckedAtMs != t0+85000 || rs[1].CheckedAtMs != t0+95000 {
			t.Fatalf("round %d: got %d, %d", round, rs[0].CheckedAtMs, rs[1].CheckedAtMs)
		}
	}
	NormalizeProbeTimes(nil, t0, 0) // must not panic
}
