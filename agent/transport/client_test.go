package transport

import (
	"context"
	"strings"
	"testing"
	"time"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestNewValidatesOptions(t *testing.T) {
	collect := func(context.Context) []*ovpv1.Sample { return nil }
	hello := &ovpv1.Hello{}
	bad := []Options{
		{HubURL: "https://h", Hello: hello, Collect: collect},                           // no credentials
		{HubURL: "https://h", EnrollToken: "ovp_enr_x", Hello: hello, Collect: collect}, // enroll without fingerprint
		{HubURL: "h", Token: "ovp_dev_x", Hello: hello, Collect: collect},               // bad URL
		{HubURL: "https://h", Token: "ovp_dev_x", Hello: hello},                         // no Collect
		{HubURL: "https://h", Token: "ovp_dev_x", Collect: collect},                     // no Hello
	}
	for i, o := range bad {
		if _, err := New(o); err == nil {
			t.Errorf("case %d: New should fail", i)
		}
	}
	if _, err := New(Options{HubURL: "https://h", Token: "ovp_dev_x", Hello: hello, Collect: collect}); err != nil {
		t.Errorf("minimal valid options rejected: %v", err)
	}
}

func TestHandshakeWithDeviceToken(t *testing.T) {
	h := newHarness(t, nil)
	hc := h.hub.accept()
	if got := hc.hdr.Get("Authorization"); got != "Bearer ovp_dev_test" {
		t.Errorf("Authorization = %q", got)
	}
	if hc.hdr.Get("X-OVP-Enroll") != "" || hc.hdr.Get("X-OVP-Fingerprint") != "" {
		t.Error("enrollment headers must not be sent together with a device token")
	}
	if hc.subprotocol != "ovp.v1" {
		t.Errorf("subprotocol = %q", hc.subprotocol)
	}
	hello := recv(t, hc.hellos, "Hello")
	if hello.Protocol != 1 || hello.Hostname != "box" || hello.AgentVersion != "0.1.0" {
		t.Errorf("Hello = %v", hello)
	}

	// Before Welcome nothing but Hello is sent; the first report waits in the queue.
	if s := h.sync(); !s.Connected || s.Ready || s.Sent != 0 || s.Queued != 1 {
		t.Errorf("before Welcome: %+v", s)
	}

	hc.welcome("")
	if w := recv(t, h.welcomes, "OnWelcome"); w.DeviceId != 12 || w.HubVersion != "0.1.0" {
		t.Errorf("Welcome = %v", w)
	}
	if hw := recv(t, hc.hardware, "Hardware"); string(hw.Json) != `{"hw":1}` {
		t.Errorf("Hardware = %s", hw.Json)
	}
	if ni := recv(t, hc.netinfo, "NetInfo"); string(ni.Json) != `{"private_ips":[]}` {
		t.Errorf("NetInfo = %s", ni.Json)
	}
	r := recv(t, hc.reports, "first Report")
	if r.CollectedAtMs != t0.UnixMilli() || r.AgeMs != 0 || len(r.Samples) != 1 || r.Samples[0].Metric != "cpu.usage" {
		t.Errorf("first Report = %v", r)
	}
	if s := h.sync(); !s.Ready || s.Sent != 1 || s.Queued != 0 || s.Interval != 30*time.Second {
		t.Errorf("after Welcome: %+v", s)
	}
}

func TestEnrollThenReconnectWithIssuedToken(t *testing.T) {
	fp := strings.Repeat("ab", 32)
	h := newHarness(t, func(_ *harness, o *Options) {
		o.Token, o.EnrollToken, o.Fingerprint = "", "ovp_enr_x", fp
	})
	hc := h.hub.accept()
	if hc.hdr.Get("X-OVP-Enroll") != "ovp_enr_x" || hc.hdr.Get("X-OVP-Fingerprint") != fp || hc.hdr.Get("Authorization") != "" {
		t.Errorf("enrollment headers = %v", hc.hdr)
	}
	recv(t, hc.hellos, "Hello")
	hc.welcome("ovp_dev_issued")
	if w := recv(t, h.welcomes, "OnWelcome"); w.IssuedToken != "ovp_dev_issued" {
		t.Errorf("issued token = %q", w.IssuedToken)
	}

	hc.drop()
	recv(t, h.disc, "disconnect")
	if s := h.sync(); s.Connected || !s.NextDial.Equal(t0.Add(time.Second)) {
		t.Errorf("after the drop: %+v, want a retry one second later", s)
	}
	h.advance(time.Second)
	hc2 := h.hub.accept()
	if hc2.hdr.Get("Authorization") != "Bearer ovp_dev_issued" || hc2.hdr.Get("X-OVP-Enroll") != "" {
		t.Errorf("reconnect headers = %v, want the issued device token", hc2.hdr)
	}
}

func TestReportsFollowConfigInterval(t *testing.T) {
	h := newHarness(t, func(_ *harness, o *Options) {
		o.DrainProbes = func() []*ovpv1.ProbeResult { return []*ovpv1.ProbeResult{{ProbeId: 7, Ok: true}} }
	})
	hc := h.connect()
	recv(t, hc.reports, "first Report")

	hc.config(5, &ovpv1.ProbeSpec{Id: 7, Kind: "tcp", Target: "127.0.0.1:80", IntervalSec: 60, TimeoutSec: 5})
	if specs := recv(t, h.probeSets, "SetProbes"); len(specs) != 1 || specs[0].Id != 7 {
		t.Errorf("SetProbes got %v", specs)
	}
	if s := h.advance(4 * time.Second); s.Sent != 1 || s.Interval != 5*time.Second {
		t.Errorf("at +4s: %+v, want no new report and a 5s interval", s)
	}
	if s := h.advance(time.Second); s.Sent != 2 {
		t.Errorf("at +5s: %+v, want the second report", s)
	}
	r := recv(t, hc.reports, "second Report")
	if r.CollectedAtMs != t0.Add(5*time.Second).UnixMilli() || r.AgeMs != 0 || r.Samples[0].Value != 2 {
		t.Errorf("second Report = %v", r)
	}
	if len(r.ProbeResults) != 1 || r.ProbeResults[0].ProbeId != 7 {
		t.Errorf("probe results = %v, want the drained result", r.ProbeResults)
	}
	if s := h.advance(5 * time.Second); s.Sent != 3 {
		t.Errorf("at +10s: %+v", s)
	}
}

func TestSetRateBoostsThenExpires(t *testing.T) {
	h := newHarness(t, nil)
	hc := h.connect()
	recv(t, hc.reports, "first Report")

	hc.setRate(1, 90)
	hc.refreshHardware() // messages are handled in order, so the reply proves SetRate was applied
	recv(t, hc.hardware, "Hardware after RefreshHardware")

	for i := 1; i <= 90; i++ {
		if s := h.advance(time.Second); s.Sent != uint64(1+i) {
			t.Fatalf("at +%ds: sent %d reports, want %d", i, s.Sent, 1+i)
		}
	}
	// The boost ended at +90s; the next report follows a full base interval later.
	if s := h.advance(29 * time.Second); s.Sent != 91 || s.Interval != 30*time.Second {
		t.Errorf("at +119s: %+v, want 91 reports and the base interval", s)
	}
	if s := h.advance(time.Second); s.Sent != 92 {
		t.Errorf("at +120s: %+v, want 92 reports", s)
	}
}

func TestSetRateIsClamped(t *testing.T) {
	h := newHarness(t, nil)
	hc := h.connect()
	hc.setRate(0, 9999) // interval below the minimum, ttl above the maximum
	hc.refreshHardware()
	recv(t, hc.hardware, "Hardware after RefreshHardware")
	if s := h.sync(); s.Interval != time.Second {
		t.Errorf("interval = %v, want the 1s minimum", s.Interval)
	}
	if s := h.advance(119 * time.Second); s.Interval != time.Second {
		t.Errorf("at +119s: interval = %v, want the boost still active", s.Interval)
	}
	if s := h.advance(time.Second); s.Interval != 30*time.Second {
		t.Errorf("at +120s: interval = %v, want the base interval (ttl capped at 120s)", s.Interval)
	}
}

func TestBackfillAfterReconnect(t *testing.T) {
	h := newHarness(t, nil)
	hc := h.connect()
	recv(t, hc.reports, "first Report")
	hc.config(10)
	recv(t, h.probeSets, "SetProbes")

	h.hub.reject.Store(503)
	hc.drop()
	recv(t, h.disc, "disconnect") // retry in 1s

	if s := h.advance(10 * time.Second); s.Queued != 1 { // +10s: report queued, redial fails
		t.Fatalf("at +10s: %+v", s)
	}
	recv(t, h.disc, "failed redial") // retry in 2s
	if s := h.advance(10 * time.Second); s.Queued != 2 {
		t.Fatalf("at +20s: %+v", s)
	}
	recv(t, h.disc, "failed redial") // retry in 4s
	h.hub.reject.Store(0)
	if s := h.advance(10 * time.Second); s.Queued != 3 { // +30s: third report queued, redial succeeds
		t.Fatalf("at +30s: %+v", s)
	}

	hc2 := h.connect()
	want := func(r *ovpv1.Report, collected time.Duration, ageMS uint32) {
		t.Helper()
		if r.CollectedAtMs != t0.Add(collected).UnixMilli() || r.AgeMs != ageMS {
			t.Errorf("report collected_at=+%dms age=%d, want +%v and %d",
				r.CollectedAtMs-t0.UnixMilli(), r.AgeMs, collected, ageMS)
		}
	}
	// Oldest first, each with the age it has when it is actually sent. Three
	// frames are far below backfillBurst, so they go out back-to-back: the
	// clock does not move between them.
	want(recv(t, hc2.reports, "backfill 1"), 10*time.Second, 20000)
	want(recv(t, hc2.reports, "backfill 2"), 20*time.Second, 10000)
	want(recv(t, hc2.reports, "backfill 3"), 30*time.Second, 0)
	if s := h.sync(); s.Sent != 4 || s.Queued != 0 {
		t.Errorf("after the backfill: %+v, want all three sent without waiting", s)
	}
}

// The hub allows a burst of 600 Report frames per connection and refills two
// per second. After a reconnect the first backfillBurst buffered reports go
// out back-to-back, the rest one per backfillGap, and a live report never
// waits behind them.
func TestBackfillBurstThenPaced(t *testing.T) {
	h := newHarness(t, nil)
	hc := h.connect()
	recv(t, hc.reports, "first Report")
	hc.config(1) // 1s interval: the buffer holds 600 reports
	recv(t, h.probeSets, "SetProbes")

	h.hub.reject.Store(503)
	hc.drop()
	recv(t, h.disc, "disconnect")
	// One report per second while every redial fails. The buffer is a ring,
	// so once more than 600 seconds have passed it holds exactly the newest 600.
	for i := 0; i < 620; i++ {
		h.advance(time.Second)
	}
	h.hub.reject.Store(0)
	hc2 := h.redial()
	recv(t, hc2.hellos, "Hello")
	before := h.sync()
	if before.Queued != 600 || before.Ready {
		t.Fatalf("before Welcome: %+v, want 600 buffered reports", before)
	}
	now := h.clk.Now() // the newest buffered report was collected at this instant

	hc2.welcome("")
	recv(t, h.welcomes, "OnWelcome")
	recv(t, hc2.hardware, "Hardware")
	recv(t, hc2.netinfo, "NetInfo")

	// The first 500 arrive although the clock stands still, oldest first.
	for i := 0; i < backfillBurst; i++ {
		r := recv(t, hc2.reports, "burst frame")
		age := time.Duration(599-i) * time.Second
		if r.CollectedAtMs != now.Add(-age).UnixMilli() || r.AgeMs != uint32(age/time.Millisecond) {
			t.Fatalf("burst frame %d: collected_at=%d age=%d, want %d and %d",
				i, r.CollectedAtMs, r.AgeMs, now.Add(-age).UnixMilli(), age/time.Millisecond)
		}
	}
	if s := h.sync(); s.Sent != before.Sent+backfillBurst || s.Queued != 100 {
		t.Fatalf("after the burst: %+v, want %d sent and 100 still buffered", s, before.Sent+backfillBurst)
	}

	// The 501st waits for the pacing gap.
	if s := h.advance(backfillGap - time.Millisecond); s.Sent != before.Sent+backfillBurst {
		t.Fatalf("1ms before the gap is over: sent %d, want still %d", s.Sent, before.Sent+backfillBurst)
	}
	if s := h.advance(time.Millisecond); s.Sent != before.Sent+backfillBurst+1 || s.Queued != 99 {
		t.Fatalf("one gap after the burst: %+v, want exactly one more frame", s)
	}
	if r := recv(t, hc2.reports, "frame 501"); r.CollectedAtMs != now.Add(-99*time.Second).UnixMilli() || r.AgeMs != 99600 {
		t.Errorf("frame 501: collected_at=%d age=%d", r.CollectedAtMs, r.AgeMs)
	}

	// One more gap later (+1.2s) the next collection is also due (+1s). The
	// live report goes out first with age 0; the paced backfill frame follows.
	if s := h.advance(backfillGap); s.Sent != before.Sent+backfillBurst+3 || s.Queued != 98 {
		t.Fatalf("two gaps after the burst: %+v, want one live and one backfill frame more", s)
	}
	live := recv(t, hc2.reports, "live report")
	if live.CollectedAtMs != now.Add(2*backfillGap).UnixMilli() || live.AgeMs != 0 {
		t.Errorf("live report: collected_at=+%dms age=%d, want it sent ahead of the backfill with age 0",
			live.CollectedAtMs-now.UnixMilli(), live.AgeMs)
	}
	if r := recv(t, hc2.reports, "frame 502"); r.CollectedAtMs != now.Add(-98*time.Second).UnixMilli() || r.AgeMs != 99200 {
		t.Errorf("frame 502: collected_at=%d age=%d", r.CollectedAtMs, r.AgeMs)
	}
}

func TestReportsOlderThanAnHourAreDropped(t *testing.T) {
	h := newHarness(t, nil)
	hc := h.connect()
	recv(t, hc.reports, "first Report")

	h.hub.reject.Store(503)
	hc.drop()
	recv(t, h.disc, "disconnect")
	h.advance(30 * time.Second) // report A collected at +30s
	recv(t, h.disc, "failed redial")
	if s := h.advance(2 * time.Hour); s.Queued != 2 { // report B collected at +2h30s
		t.Fatalf("queued %d, want 2", s.Queued)
	}
	recv(t, h.disc, "failed redial") // retry in 4s
	h.hub.reject.Store(0)
	h.advance(4 * time.Second)

	hc2 := h.connect()
	r := recv(t, hc2.reports, "the fresh report")
	if r.CollectedAtMs != t0.Add(2*time.Hour+30*time.Second).UnixMilli() || r.AgeMs != 4000 {
		t.Errorf("got collected_at=+%dms age=%d, want only the report from +2h30s", r.CollectedAtMs-t0.UnixMilli(), r.AgeMs)
	}
	if s := h.sync(); s.Queued != 0 || s.Sent != 2 {
		t.Errorf("after backfill: %+v, want the stale report dropped unsent", s)
	}
}

func TestRefreshHardwareAndPeriodicNetInfo(t *testing.T) {
	h := newHarness(t, nil)
	hc := h.connect()
	hc.refreshHardware()
	if hw := recv(t, hc.hardware, "Hardware after RefreshHardware"); string(hw.Json) != `{"hw":1}` {
		t.Errorf("Hardware = %s", hw.Json)
	}
	h.advance(5 * time.Minute)
	recv(t, hc.netinfo, "NetInfo five minutes after Welcome")
	h.advance(5 * time.Minute)
	recv(t, hc.netinfo, "NetInfo ten minutes after Welcome")
}

func TestUpgradeCallbackAndResult(t *testing.T) {
	h := newHarness(t, nil)
	hc := h.connect()
	hc.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Upgrade{Upgrade: &ovpv1.Upgrade{
		Version: "0.2.0", Url: "/dl/ovp-agent_0.2.0_linux_amd64", Sha256: "ab", Size: 3,
	}}})
	if u := recv(t, h.upgrades, "OnUpgrade"); u.Version != "0.2.0" || u.Size != 3 {
		t.Errorf("Upgrade = %v", u)
	}
	h.c.SendUpgradeResult(&ovpv1.UpgradeResult{Version: "0.2.0", Ok: false, Error: "sha256 mismatch"})
	if r := recv(t, hc.results, "UpgradeResult"); r.Version != "0.2.0" || r.Ok || r.Error != "sha256 mismatch" {
		t.Errorf("UpgradeResult = %v", r)
	}
}

func TestUpgradeResultWaitsForWelcome(t *testing.T) {
	h := newHarness(t, nil)
	hc := h.hub.accept()
	recv(t, hc.hellos, "Hello")
	h.c.SendUpgradeResult(&ovpv1.UpgradeResult{Version: "0.2.0", Ok: true})
	h.sync()
	select {
	case r := <-hc.results:
		t.Fatalf("UpgradeResult %v was sent before Welcome", r)
	default:
	}
	hc.welcome("")
	if r := recv(t, hc.results, "UpgradeResult after Welcome"); !r.Ok || r.Version != "0.2.0" {
		t.Errorf("UpgradeResult = %v", r)
	}
}

// A boost can never be slower than the base interval, so a huge SetRate
// interval must not silence the agent.
func TestSetRateBoostNeverSlowerThanBase(t *testing.T) {
	h := newHarness(t, nil)
	hc := h.connect()
	recv(t, hc.reports, "first Report")
	hc.setRate(3600, 90)
	hc.refreshHardware()
	recv(t, hc.hardware, "Hardware after RefreshHardware")
	if s := h.sync(); s.Interval != 30*time.Second {
		t.Fatalf("interval = %v, want it bounded by the 30s base", s.Interval)
	}
	for i := 1; i <= 6; i++ { // 180s: across the boost expiry at +90s
		if s := h.advance(30 * time.Second); s.Sent != uint64(1+i) {
			t.Fatalf("at +%ds: sent %d, want %d", 30*i, s.Sent, 1+i)
		}
	}
}

// When the TTL ends the base interval is back at once: no gap longer than base.
func TestSetRateExpiryRestoresBaseInterval(t *testing.T) {
	h := newHarness(t, nil)
	hc := h.connect()
	recv(t, hc.reports, "first Report")
	hc.setRate(1, 5)
	hc.refreshHardware()
	recv(t, hc.hardware, "Hardware after RefreshHardware")
	for i := 1; i <= 5; i++ {
		if s := h.advance(time.Second); s.Sent != uint64(1+i) {
			t.Fatalf("at +%ds: sent %d, want %d", i, s.Sent, 1+i)
		}
	}
	if s := h.sync(); s.Interval != 30*time.Second {
		t.Errorf("after the TTL: interval = %v, want the base", s.Interval)
	}
	if s := h.advance(29 * time.Second); s.Sent != 6 {
		t.Errorf("at +34s: %+v, want no report yet", s)
	}
	if s := h.advance(time.Second); s.Sent != 7 {
		t.Errorf("at +35s: %+v, want a report one base interval after the last", s)
	}
}
