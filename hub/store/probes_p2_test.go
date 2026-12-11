package store

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"google.golang.org/protobuf/proto"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func f64p(v float64) *float64 { return &v }

func TestAddAndReadProbes(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "web-1")

	agent := Probe{DeviceID: dev, Name: "login flow", Kind: "multistep", IntervalSec: 60, TimeoutSec: 10,
		Severity: "critical", Enabled: true,
		Params: ProbeParams{Steps: []ProbeStep{
			{Method: "POST", URL: "https://example.com/login", Body: `{"u":"a"}`, ExpectStatus: 200,
				Headers: map[string]string{"Content-Type": "application/json"}, Extract: map[string]string{"token": "data.token"}},
			{URL: "https://example.com/me", JSONPath: "name", JSONExpect: "== a"},
		}}}
	agentID, err := st.AddProbe(ctx, &agent, "")
	if err != nil {
		t.Fatal(err)
	}
	hub := Probe{Name: "cert", Kind: "tls", Target: "example.com:443", IntervalSec: 300, TimeoutSec: 10,
		Severity: "warning", Enabled: true, Params: ProbeParams{MinDays: 14}}
	hubID, err := st.AddProbe(ctx, &hub, "")
	if err != nil {
		t.Fatal(err)
	}

	got, err := st.ProbeByID(ctx, agentID)
	if err != nil {
		t.Fatal(err)
	}
	want := agent
	want.ID, want.Runner, want.CreatedAt = agentID, "agent", t0
	if !reflect.DeepEqual(*got, want) {
		t.Errorf("agent probe = %+v\nwant %+v", *got, want)
	}
	got, err = st.ProbeByID(ctx, hubID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DeviceID != 0 || got.Runner != "hub" || got.Params.MinDays != 14 || got.LastOK != nil || got.LastValue != nil {
		t.Errorf("hub probe = %+v", *got)
	}
	if _, err := st.ProbeByID(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("ProbeByID(999) error = %v, want ErrNotFound", err)
	}

	all, _ := st.ListProbes(ctx, 0)
	mine, _ := st.ListProbes(ctx, dev)
	hubs, err := st.ListHubProbes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || len(mine) != 1 || mine[0].ID != agentID || len(hubs) != 1 || hubs[0].ID != hubID {
		t.Errorf("all=%d mine=%d hubs=%d", len(all), len(mine), len(hubs))
	}

	var dbDev sql.NullInt64
	if err := st.Reader().QueryRow(`SELECT device_id FROM probes WHERE id = ?`, hubID).Scan(&dbDev); err != nil || dbDev.Valid {
		t.Errorf("hub probe device_id = %v (err %v), want NULL", dbDev, err)
	}
}

func TestReplaceProbe(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "web-1")
	id, err := st.AddProbe(ctx, &Probe{DeviceID: dev, Name: "dns", Kind: "dns", Target: "example.com",
		IntervalSec: 60, TimeoutSec: 5, Severity: "warning", Enabled: true}, "")
	if err != nil {
		t.Fatal(err)
	}

	upd := Probe{ID: id, DeviceID: 0, Kind: "push", Name: "dns v6", Target: "example.org", IntervalSec: 120, TimeoutSec: 8,
		Expect: "2001:db8::1", Severity: "critical", Enabled: false, Params: ProbeParams{DNSType: "AAAA", DNSServer: "192.168.1.1"}}
	if err := st.ReplaceProbe(ctx, &upd); err != nil {
		t.Fatal(err)
	}
	got, _ := st.ProbeByID(ctx, id)
	if got.Name != "dns v6" || got.Target != "example.org" || got.IntervalSec != 120 || got.TimeoutSec != 8 ||
		got.Expect != "2001:db8::1" || got.Severity != "critical" || got.Enabled || got.Params.DNSType != "AAAA" {
		t.Errorf("after ReplaceProbe: %+v", *got)
	}
	if got.Kind != "dns" || got.DeviceID != dev || got.Runner != "agent" {
		t.Errorf("kind, device and runner must not change: %+v", *got)
	}
	if err := st.ReplaceProbe(ctx, &Probe{ID: 999, Name: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("ReplaceProbe(999) error = %v, want ErrNotFound", err)
	}
}

func TestProbeByPushTokenHash(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	id, err := st.AddProbe(ctx, &Probe{Name: "nightly backup", Kind: "push", IntervalSec: 86400, TimeoutSec: 10,
		Severity: "warning", Enabled: true, Params: ProbeParams{GraceSec: 600}}, "hash-1")
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.ProbeByPushTokenHash(ctx, "hash-1")
	if err != nil || got.ID != id || got.Params.GraceSec != 600 {
		t.Fatalf("ProbeByPushTokenHash = %+v, %v", got, err)
	}
	for _, h := range []string{"", "nope"} {
		if _, err := st.ProbeByPushTokenHash(ctx, h); !errors.Is(err, ErrNotFound) {
			t.Errorf("ProbeByPushTokenHash(%q) error = %v, want ErrNotFound", h, err)
		}
	}
	if _, err := st.AddProbe(ctx, &Probe{Name: "dup", Kind: "push", IntervalSec: 60, TimeoutSec: 10, Severity: "warning"}, "hash-1"); err == nil {
		t.Error("a second probe with the same token hash must be rejected")
	}
}

func TestRecordProbeResult(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "web-1")
	hubID, _ := st.AddProbe(ctx, &Probe{Name: "cert", Kind: "tls", Target: "example.com:443", IntervalSec: 300, TimeoutSec: 10, Severity: "warning", Enabled: true}, "")
	devID, _ := st.AddProbe(ctx, &Probe{DeviceID: dev, Name: "ping", Kind: "icmp", Target: "192.168.1.1", IntervalSec: 60, TimeoutSec: 5, Severity: "warning", Enabled: true}, "")

	if err := st.RecordProbeResult(ctx, 0, &ovpv1.ProbeResult{ProbeId: hubID, Ok: true, LatencyMs: 40, Detail: "valid", Value: 61, HasValue: true}, t0+1000); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ? AND ts = ? AND ok = 1 AND latency_ms = 40 AND detail = 'valid' AND value = 61`, hubID, t0+1000); n != 1 {
		t.Fatal("hub result not stored with its value")
	}
	got, _ := st.ProbeByID(ctx, hubID)
	if got.LastOK == nil || !*got.LastOK || got.LastCheckedAt != t0+1000 || !reflect.DeepEqual(got.LastValue, f64p(61)) {
		t.Errorf("hub probe state = %+v", *got)
	}

	// A later result without a value clears last_value.
	if err := st.RecordProbeResult(ctx, 0, &ovpv1.ProbeResult{ProbeId: hubID, Ok: false, Detail: "tls: timeout"}, t0+2000); err != nil {
		t.Fatal(err)
	}
	got, _ = st.ProbeByID(ctx, hubID)
	if got.LastOK == nil || *got.LastOK || got.LastValue != nil {
		t.Errorf("after a failure without value: %+v", *got)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ? AND ts = ? AND value IS NULL`, hubID, t0+2000); n != 1 {
		t.Error("result without value must store NULL")
	}

	// Nobody writes results for a probe it does not own.
	_ = st.RecordProbeResult(ctx, dev, &ovpv1.ProbeResult{ProbeId: hubID, Ok: true}, t0+3000)
	_ = st.RecordProbeResult(ctx, 0, &ovpv1.ProbeResult{ProbeId: devID, Ok: true}, t0+3000)
	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_raw WHERE ts = ?`, t0+3000); n != 0 {
		t.Errorf("results written across owners: %d", n)
	}

	// While sample writes are paused (disk guard), results are dropped.
	st.SetSampleWritesPaused(true)
	if err := st.RecordProbeResult(ctx, 0, &ovpv1.ProbeResult{ProbeId: hubID, Ok: true}, t0+4000); err != nil {
		t.Fatal(err)
	}
	st.SetSampleWritesPaused(false)
	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_raw WHERE ts = ?`, t0+4000); n != 0 {
		t.Error("result written while writes were paused")
	}
}

func TestAgentResultsCarryValue(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "web-1")
	id, _ := st.AddProbe(ctx, &Probe{DeviceID: dev, Name: "ping", Kind: "icmp", Target: "192.168.1.1", IntervalSec: 60, TimeoutSec: 5, Severity: "warning", Enabled: true}, "")

	recv := t0 + 100000
	st.AppendProbeResults(dev, []*ovpv1.ProbeResult{
		{ProbeId: id, CheckedAtMs: 1000, Ok: true, LatencyMs: 3, Value: 25, HasValue: true},
		{ProbeId: id, CheckedAtMs: 61000, Ok: true, LatencyMs: 5, Value: 75, HasValue: true},
	}, recv, 0)
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ? AND value IN (25, 75)`, id); n != 2 {
		t.Fatalf("values stored = %d, want 2", n)
	}
	got, _ := st.ProbeByID(ctx, id)
	if !reflect.DeepEqual(got.LastValue, f64p(75)) {
		t.Errorf("last_value = %v, want 75", got.LastValue)
	}

	hour := recv - recv%3_600_000
	if err := st.RollupProbesTo1h(ctx, hour, hour+3_600_000); err != nil {
		t.Fatal(err)
	}
	var avg sql.NullFloat64
	var total int
	if err := st.Reader().QueryRow(`SELECT total, avg_value FROM probe_results_1h WHERE probe_id = ?`, id).Scan(&total, &avg); err != nil {
		t.Fatal(err)
	}
	if total != 2 || !avg.Valid || avg.Float64 != 50 {
		t.Errorf("hourly row: total=%d avg_value=%v, want 2 and 50", total, avg)
	}
}

func TestRollupWithoutValuesKeepsNull(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	id, _ := st.AddProbe(ctx, &Probe{Name: "tcp", Kind: "tcp", Target: "example.com:22", IntervalSec: 60, TimeoutSec: 5, Severity: "warning", Enabled: true}, "")
	_ = st.RecordProbeResult(ctx, 0, &ovpv1.ProbeResult{ProbeId: id, Ok: true, LatencyMs: 9}, t0+1000)
	if err := st.RollupProbesTo1h(ctx, t0, t0+3_600_000); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_1h WHERE probe_id = ? AND avg_value IS NULL AND avg_latency_ms = 9`, id); n != 1 {
		t.Error("hourly row must exist with avg_value NULL")
	}
}

func TestProbeSpec(t *testing.T) {
	p := Probe{ID: 7, Kind: "multistep", IntervalSec: 60, TimeoutSec: 10, Expect: "ok", ExpectStatus: 204,
		Params: ProbeParams{JSONPath: "a.b", JSONExpect: "> 1", MinDays: 14, Count: 5, DNSType: "MX", DNSServer: "192.168.1.1",
			Steps: []ProbeStep{{Method: "POST", URL: "https://h/x", Headers: map[string]string{"A": "b"}, Body: "{}",
				ExpectStatus: 201, Expect: "done", JSONPath: "id", JSONExpect: "exists", Extract: map[string]string{"id": "id"}}}}}
	want := &ovpv1.ProbeSpec{Id: 7, Kind: "multistep", IntervalSec: 60, TimeoutSec: 10, Expect: "ok", ExpectStatus: 204,
		JsonPath: "a.b", JsonExpect: "> 1", MinDays: 14, Count: 5, DnsType: "MX", DnsServer: "192.168.1.1",
		Steps: []*ovpv1.HttpStep{{Method: "POST", Url: "https://h/x", Headers: map[string]string{"A": "b"}, Body: "{}",
			ExpectStatus: 201, Expect: "done", JsonPath: "id", JsonExpect: "exists", Extract: map[string]string{"id": "id"}}}}
	got := p.Spec()
	if !proto.Equal(got, want) {
		t.Errorf("Spec() = %v\nwant     %v", got, want)
	}
}

// Editing a probe drops its last result, which belonged to the previous
// definition (phase-1 UpdateProbe semantics, watch A10-2).
func TestReplaceProbeResetsLastResult(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	id, err := st.AddProbe(ctx, &Probe{Name: "cert", Kind: "tls", Target: "example.com:443", IntervalSec: 300,
		TimeoutSec: 10, Severity: "warning", Enabled: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RecordProbeResult(ctx, 0, &ovpv1.ProbeResult{ProbeId: id, Ok: true, Value: 30, HasValue: true}, t0+1000); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceProbe(ctx, &Probe{ID: id, Name: "cert", Target: "example.org:443", IntervalSec: 300,
		TimeoutSec: 10, Severity: "warning", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	got, err := st.ProbeByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastOK != nil || got.LastCheckedAt != 0 || got.LastValue != nil {
		t.Errorf("last result after ReplaceProbe: ok=%v checked=%d value=%v, want all reset", got.LastOK, got.LastCheckedAt, got.LastValue)
	}
}

// The phase-1 GetProbe reads hub probes too (watch A10-3), so history and
// delete of a hub probe work before the REST layer switches to ProbeByID.
func TestGetProbeReadsHubProbes(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	id, err := st.AddProbe(ctx, &Probe{Name: "cron", Kind: "push", IntervalSec: 3600, TimeoutSec: 10,
		Severity: "warning", Enabled: true, Params: ProbeParams{GraceSec: 60}}, "hash-x")
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.GetProbe(ctx, id)
	if err != nil || got.DeviceID != 0 || got.Runner != "hub" || got.Params.GraceSec != 60 {
		t.Fatalf("GetProbe(hub probe) = %+v, %v", got, err)
	}
	if err := st.DeleteProbe(ctx, id); err != nil {
		t.Fatalf("DeleteProbe(hub probe): %v", err)
	}
	if _, err := st.GetProbe(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetProbe after delete: %v, want ErrNotFound", err)
	}
}

func TestAddProbeTokenHashOnlyForHubPush(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "web-1")
	for _, p := range []Probe{
		{Name: "cert", Kind: "tls", Target: "example.com:443"},
		{DeviceID: dev, Name: "beat", Kind: "push"},
	} {
		p.IntervalSec, p.TimeoutSec, p.Severity = 60, 10, "warning"
		if _, err := st.AddProbe(ctx, &p, "hash-1"); err == nil {
			t.Errorf("%s probe on device %d accepted a push token hash", p.Kind, p.DeviceID)
		}
	}
	var n int
	if err := st.Reader().QueryRow(`SELECT COUNT(*) FROM probes`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("probes stored: %d, %v", n, err)
	}
}
