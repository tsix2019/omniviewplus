package ingest

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/proto/validate"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func sample(metric, label string, v float64) *ovpv1.Sample {
	return &ovpv1.Sample{Metric: metric, Label: label, Value: v}
}

func reportMsg(ageMS uint32, samples ...*ovpv1.Sample) *ovpv1.AgentMessage {
	return &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Report{Report: &ovpv1.Report{
		CollectedAtMs: 42, // the agent's clock is wrong on purpose; the hub must not use it
		AgeMs:         ageMS,
		Samples:       samples,
	}}}
}

func (e *env) flush(t *testing.T) {
	t.Helper()
	if err := e.st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e *env) text(t *testing.T, q string, args ...any) string {
	t.Helper()
	var s string
	if err := e.st.Reader().QueryRow(q, args...).Scan(&s); err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	return s
}

func (e *env) waitReport(t *testing.T) reportEvent {
	t.Helper()
	select {
	case r := <-e.reports:
		return r
	case <-time.After(ioTimeout):
		t.Fatal("no OnReport callback")
		return reportEvent{}
	}
}

func (e *env) lastSeen(t *testing.T, id int64) int64 {
	t.Helper()
	d, err := e.st.GetDevice(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d.LastSeen
}

func TestReportIsStoredAtReceiveTimeMinusAge(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	e.clk.Advance(10 * time.Second)
	send(t, c, reportMsg(4000, sample("cpu.usage", "", 12.5), sample("disk.usage", "/", 40)))
	e.waitFrames(t, 1)
	want := t0 + 10_000 - 4_000

	ev := e.waitReport(t)
	if ev.id != id || ev.ts != want || len(ev.samples) != 2 || ev.samples[0].GetMetric() != "cpu.usage" {
		t.Fatalf("OnReport = %+v, want device %d at %d with 2 samples", ev, id, want)
	}
	e.flush(t)
	if got, ok := e.st.LatestValue(id, "cpu.usage", ""); !ok || got.TS != want || got.Value != 12.5 {
		t.Fatalf("latest cpu.usage = %+v, %v", got, ok)
	}
	if got, ok := e.st.LatestValue(id, "disk.usage", "/"); !ok || got.TS != want || got.Value != 40 {
		t.Fatalf("latest disk.usage = %+v, %v", got, ok)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM samples_raw WHERE ts = ?`, want); n != 2 {
		t.Fatalf("samples_raw rows at %d = %d, want 2", want, n)
	}
	if got := e.lastSeen(t, id); got != t0+10_000 {
		t.Fatalf("last_seen = %d, want the receive time %d", got, t0+10_000)
	}
}

func TestReportOlderThanOneHourIsDropped(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	e.clk.Advance(10 * time.Second)
	send(t, c, reportMsg(3_600_001, sample("cpu.usage", "", 1)))
	e.waitFrames(t, 1)
	e.flush(t)
	if n := e.count(t, `SELECT COUNT(*) FROM samples_raw`); n != 0 {
		t.Fatalf("samples_raw = %d rows, a report older than one hour must be dropped", n)
	}
	select {
	case ev := <-e.reports:
		t.Fatalf("OnReport fired for a dropped report: %+v", ev)
	default:
	}
	if got := e.lastSeen(t, id); got != t0+10_000 {
		t.Fatalf("last_seen = %d; a dropped report still proves the device is alive", got)
	}

	// Exactly one hour old is still accepted.
	send(t, c, reportMsg(3_600_000, sample("cpu.usage", "", 2)))
	e.waitFrames(t, 1)
	if ev := e.waitReport(t); ev.ts != t0+10_000-3_600_000 {
		t.Fatalf("ts = %d, want %d", ev.ts, t0+10_000-3_600_000)
	}
}

func TestReportWithTooManySamplesIsDropped(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	samples := make([]*ovpv1.Sample, validate.MaxSamples+1)
	for i := range samples {
		samples[i] = sample("cpu.usage", "", 1)
	}
	send(t, c, reportMsg(0, samples...))
	send(t, c, reportMsg(0, sample("cpu.usage", "", 2)))
	e.waitFrames(t, 2)
	if ev := e.waitReport(t); len(ev.samples) != 1 {
		t.Fatalf("OnReport got %d samples; the oversized report must be dropped and the next one handled", len(ev.samples))
	}
}

func TestProbeResultsAreFilteredAndNormalized(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	other, _ := e.addDevice(t, "web-2")
	p1 := e.addProbe(t, id, "p1", "http", true)
	p2 := e.addProbe(t, id, "p2", "tcp", false)
	p3 := e.addProbe(t, other, "p3", "tcp", true)
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	e.clk.Advance(10 * time.Second)
	m := reportMsg(2000)
	m.GetReport().ProbeResults = []*ovpv1.ProbeResult{
		{ProbeId: p1, CheckedAtMs: 5_000_000 - 30_000, Ok: false, LatencyMs: 5000, Detail: "timeout"},
		{ProbeId: p1, CheckedAtMs: 5_000_000, Ok: true, LatencyMs: 12},
		{ProbeId: p2, CheckedAtMs: 5_000_000, Ok: true}, // disabled: not in Config
		{ProbeId: p3, CheckedAtMs: 5_000_000, Ok: true}, // another device's probe
		{ProbeId: 999, CheckedAtMs: 5_000_000, Ok: true},
	}
	send(t, c, m)
	e.waitFrames(t, 1)

	newest := t0 + 10_000 - 2_000
	var got []probeEvent
	for len(e.probes) > 0 {
		got = append(got, <-e.probes)
	}
	if len(got) != 2 {
		t.Fatalf("OnProbe fired %d times, want 2 (only results of probes in the device's Config)", len(got))
	}
	if got[0].id != id || got[0].r.GetProbeId() != p1 || got[0].r.GetOk() || got[0].r.GetCheckedAtMs() != newest-30_000 || got[0].r.GetDetail() != "timeout" {
		t.Fatalf("first OnProbe = %+v", got[0].r)
	}
	if !got[1].r.GetOk() || got[1].r.GetCheckedAtMs() != newest || got[1].r.GetLatencyMs() != 12 {
		t.Fatalf("second OnProbe = %+v", got[1].r)
	}
	if ev := e.waitReport(t); ev.ts != newest || len(ev.samples) != 0 {
		t.Fatalf("OnReport = %+v", ev)
	}

	e.flush(t)
	if n := e.count(t, `SELECT COUNT(*) FROM probe_results_raw`); n != 2 {
		t.Fatalf("probe_results_raw = %d rows, want 2", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ? AND ts IN (?, ?)`, p1, newest, newest-30_000); n != 2 {
		t.Fatalf("probe results are not stored at hub time")
	}
	if n := e.count(t, `SELECT last_checked_at FROM probes WHERE id = ?`, p1); n != newest {
		t.Fatalf("last_checked_at = %d, want %d", n, newest)
	}
	if n := e.count(t, `SELECT last_ok FROM probes WHERE id = ?`, p1); n != 1 {
		t.Fatalf("last_ok = %d, want 1 (the newest result succeeded)", n)
	}
}

func TestProbeAddedByPushConfigIsAccepted(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	p := e.addProbe(t, id, "late", "tcp", true)
	m := reportMsg(0)
	m.GetReport().ProbeResults = []*ovpv1.ProbeResult{{ProbeId: p, CheckedAtMs: 1, Ok: true}}
	send(t, c, m)
	e.waitFrames(t, 1)
	if len(e.probes) != 0 {
		t.Fatal("a probe the agent was never told about must be ignored")
	}

	e.hub.PushConfig(id)
	if recv(t, c).GetConfig() == nil {
		t.Fatal("PushConfig did not send Config")
	}
	send(t, c, m)
	e.waitFrames(t, 1)
	if len(e.probes) != 1 {
		t.Fatalf("OnProbe fired %d times after PushConfig, want 1", len(e.probes))
	}
}

func TestHardwareAndNetInfoAreSaved(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{
		Json: []byte(`{"cpu":{"model":"Intel N100","cores":4}}`)}}})
	send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_NetInfo{NetInfo: &ovpv1.NetInfo{
		Json: []byte(`{"private_ips":["192.168.1.10"]}`)}}})
	e.waitFrames(t, 2)

	if s := e.text(t, `SELECT json FROM device_inventory WHERE device_id = ? AND kind = 'hardware'`, id); !strings.Contains(s, "Intel N100") {
		t.Fatalf("hardware inventory = %q", s)
	}
	if s := e.text(t, `SELECT json FROM device_inventory WHERE device_id = ? AND kind = 'netinfo'`, id); !strings.Contains(s, "192.168.1.10") {
		t.Fatalf("netinfo inventory = %q", s)
	}
	if n := e.count(t, `SELECT updated_at FROM device_inventory WHERE device_id = ? AND kind = 'hardware'`, id); n != t0 {
		t.Fatalf("updated_at = %d, want %d", n, t0)
	}
}

func TestOversizedHardwareIsRejected(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	big := `{"x":"` + strings.Repeat("a", validate.MaxHardwareBytes) + `"}`
	send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{Json: []byte(big)}}})
	e.waitFrames(t, 1)
	if n := e.count(t, `SELECT COUNT(*) FROM device_inventory`); n != 0 {
		t.Fatalf("device_inventory = %d rows; inventory above the size limit must be rejected", n)
	}
}

func TestHardwareRateLimitDropsExtraFrames(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	for _, model := range []string{"first", "second", "third"} {
		send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{
			Json: []byte(`{"cpu":{"model":"` + model + `"}}`)}}})
	}
	e.waitFrames(t, 3)
	if s := e.text(t, `SELECT json FROM device_inventory WHERE device_id = ? AND kind = 'hardware'`, id); !strings.Contains(s, "second") {
		t.Fatalf("hardware inventory = %q; the third frame within a minute must be dropped", s)
	}

	e.clk.Advance(30 * time.Second) // one token is back
	send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{
		Json: []byte(`{"cpu":{"model":"fourth"}}`)}}})
	e.waitFrames(t, 1)
	if s := e.text(t, `SELECT json FROM device_inventory WHERE device_id = ? AND kind = 'hardware'`, id); !strings.Contains(s, "fourth") {
		t.Fatalf("hardware inventory = %q after the bucket refilled", s)
	}
}

func TestUpgradeResultCallback(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	type result struct {
		id int64
		r  *ovpv1.UpgradeResult
	}
	got := make(chan result, 1)
	e.hub.OnUpgradeResult(func(deviceID int64, r *ovpv1.UpgradeResult) { got <- result{deviceID, r} })
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_UpgradeResult{UpgradeResult: &ovpv1.UpgradeResult{
		Version: "0.2.0", Ok: false, Error: "checksum\x00 mismatch " + strings.Repeat("x", 400)}}})
	e.waitFrames(t, 1)
	select {
	case res := <-got:
		if res.id != id || res.r.GetVersion() != "0.2.0" || res.r.GetOk() {
			t.Fatalf("callback got %+v", res)
		}
		if msg := res.r.GetError(); strings.ContainsRune(msg, 0) || len([]rune(msg)) > 256 || !strings.HasPrefix(msg, "checksum") {
			t.Fatalf("error text was not cleaned: %d runes", len([]rune(msg)))
		}
	default:
		t.Fatal("OnUpgradeResult callback was not called")
	}
}

func TestRepeatedHelloIsIgnored(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	send(t, c, helloMsg())
	send(t, c, &ovpv1.AgentMessage{})
	send(t, c, reportMsg(0, sample("cpu.usage", "", 1)))
	e.waitFrames(t, 3)
	if ev := e.waitReport(t); len(ev.samples) != 1 {
		t.Fatalf("OnReport = %+v", ev)
	}
}

func TestSustainedReportFloodIsDisconnectedWith4029(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	l := defaultLimits()
	l.reportBurst = 2 // steady state: 2 frames per second, nothing saved up
	e.hub.lim = l
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	// Three reports per second: two pass, the third is dropped. The first
	// drop happens at second 0, so the 30 second grace ends with the drop
	// at second 30.
	for sec := 0; sec <= 30; sec++ {
		for i := 0; i < 3; i++ {
			send(t, c, reportMsg(0, sample("cpu.usage", "", float64(i))))
		}
		e.waitFrames(t, 3)
		e.clk.Advance(time.Second)
	}
	wantClose(t, c, ovpv1.CloseRateLimited)
	if n := len(e.reports); n != 62 {
		t.Fatalf("OnReport fired %d times, want 62 (2 per second for 31 seconds)", n)
	}
}

func TestShortBurstIsNotDisconnected(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	l := defaultLimits()
	l.reportBurst = 2
	e.hub.lim = l
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	// 20 seconds over the limit, then well-behaved again.
	for sec := 0; sec < 20; sec++ {
		for i := 0; i < 3; i++ {
			send(t, c, reportMsg(0, sample("cpu.usage", "", 1)))
		}
		e.waitFrames(t, 3)
		e.clk.Advance(time.Second)
	}
	for len(e.reports) > 0 {
		<-e.reports
	}
	e.clk.Advance(30 * time.Second)
	send(t, c, reportMsg(0, sample("cpu.usage", "", 7)))
	e.waitFrames(t, 1)
	if ev := e.waitReport(t); ev.samples[0].GetValue() != 7 {
		t.Fatalf("OnReport = %+v; the connection must survive a short burst", ev)
	}
}
