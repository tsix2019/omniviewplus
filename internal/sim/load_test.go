package sim_test

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/maintenance"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/sim"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// t0 is 2027-01-15T08:00:00Z, aligned to a full minute.
const t0 = int64(1_800_000_000_000)

const waitTimeout = 60 * time.Second // upper bound for waits, not a sleep

// rig is a hub (store + ingest) on a fake clock behind a test server.
type rig struct {
	st      *store.Store
	clk     *clock.Fake
	hub     *ingest.Hub
	url     string
	enroll  string
	reports atomic.Int64
	notify  chan struct{}
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	r := &rig{clk: clock.NewFake(time.UnixMilli(t0)), notify: make(chan struct{}, 1)}
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), r.clk)
	if err != nil {
		t.Fatal(err)
	}
	r.st = st

	plain, hash := ingest.NewToken(ingest.PrefixEnroll)
	r.enroll = plain
	err = st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO enroll_tokens(name, token_hash, grp, max_uses, created_at) VALUES('sim', ?, 'sim', 0, ?)`, hash, t0)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	r.hub = ingest.New(ingest.Options{
		Store: st, Clock: r.clk, ReportInterval: time.Second, HubVersion: "load-test",
		OnReport: func(int64, int64, []*ovpv1.Sample) {
			r.reports.Add(1)
			select {
			case r.notify <- struct{}{}:
			default:
			}
		},
	})
	srv := httptest.NewServer(r.hub)
	r.url = sim.AgentURL(srv.URL)
	t.Cleanup(func() {
		r.hub.Close()
		srv.Close()
		st.Close()
	})
	return r
}

// waitReports blocks until the hub has handled at least want reports.
func (r *rig) waitReports(t *testing.T, want int64) {
	t.Helper()
	deadline := time.After(waitTimeout)
	for r.reports.Load() < want {
		select {
		case <-r.notify:
		case <-deadline:
			t.Fatalf("hub handled %d reports, want %d", r.reports.Load(), want)
		}
	}
}

func (r *rig) count(t *testing.T, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := r.st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	return n
}

func TestAgentURL(t *testing.T) {
	cases := map[string]string{
		"http://127.0.0.1:4399":    "ws://127.0.0.1:4399/ws/agent",
		"https://hub.example.com/": "wss://hub.example.com/ws/agent",
		"ws://h:1":                 "ws://h:1/ws/agent",
	}
	for in, want := range cases {
		if got := sim.AgentURL(in); got != want {
			t.Errorf("AgentURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDialRejectsBadOptionsAndBadToken(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	for name, o := range map[string]sim.Options{
		"no agents":      {URL: r.url, EnrollToken: r.enroll},
		"no token":       {URL: r.url, Agents: 1},
		"too many cores": {URL: r.url, Agents: 1, EnrollToken: r.enroll, Cores: 65},
	} {
		if _, err := sim.Dial(ctx, o); err == nil {
			t.Errorf("%s: Dial succeeded", name)
		}
	}
	unknown, _ := ingest.NewToken(ingest.PrefixEnroll)
	if _, err := sim.Dial(ctx, sim.Options{URL: r.url, Agents: 2, EnrollToken: unknown}); err == nil {
		t.Fatal("Dial with an unknown enroll token succeeded")
	}
	if n := r.count(t, `SELECT COUNT(*) FROM devices`); n != 0 {
		t.Fatalf("devices = %d after failed dials", n)
	}
}

func TestRunReportsOnEveryTick(t *testing.T) {
	r := newRig(t)
	fleet, err := sim.Dial(context.Background(), sim.Options{URL: r.url, Agents: 3, EnrollToken: r.enroll, Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	defer fleet.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- fleet.Run(ctx, r.clk, 30*time.Second) }()

	r.waitReports(t, 3) // the first round is sent immediately
	r.clk.Advance(30 * time.Second)
	r.waitReports(t, 6)
	r.clk.Advance(30 * time.Second)
	r.waitReports(t, 9)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run = %v, want nil when its context ends", err)
		}
	case <-time.After(waitTimeout):
		t.Fatal("Run did not return")
	}

	if err := r.st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := fleet.DeviceIDs()[0]
	for _, ts := range []int64{t0, t0 + 30_000, t0 + 60_000} {
		if n := r.count(t, `SELECT COUNT(*) FROM samples_raw r JOIN series s ON s.id = r.series_id
			WHERE s.device_id = ? AND s.metric = ? AND r.ts = ?`, id, metrics.CPUUsage, ts); n != 1 {
			t.Fatalf("cpu.usage rows at %d = %d, want 1", ts, n)
		}
	}
	if st := fleet.Stats(); st.Agents != 3 || st.Connected != 3 || st.Reports != 9 || st.Samples != uint64(9*fleet.SamplesPerReport()) {
		t.Fatalf("stats = %+v", st)
	}
}

// A Report cut short because the caller's context ended (as at the end of an
// ovp-sim run) is not a connection failure and must not show up in Err.
func TestReportCancelledByCallerIsNotAFleetError(t *testing.T) {
	r := newRig(t)
	fleet, err := sim.Dial(context.Background(), sim.Options{URL: r.url, Agents: 2, EnrollToken: r.enroll, Seed: 5})
	if err != nil {
		t.Fatal(err)
	}
	defer fleet.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := fleet.Report(ctx, r.clk.Now()); err == nil {
		t.Fatal("Report with a cancelled context succeeded")
	}
	if err := fleet.Err(); err != nil {
		t.Fatalf("Err = %v, want nil", err)
	}
}

func TestSameSeedReconnectsToTheSameDevices(t *testing.T) {
	r := newRig(t)
	o := sim.Options{URL: r.url, Agents: 4, EnrollToken: r.enroll, Seed: 3}
	first, err := sim.Dial(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	ids := first.DeviceIDs()
	first.Close()

	second, err := sim.Dial(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	for i, id := range second.DeviceIDs() {
		if id != ids[i] {
			t.Fatalf("agent %d became device %d, was %d", i, id, ids[i])
		}
	}
	if n := r.count(t, `SELECT COUNT(*) FROM devices`); n != 4 {
		t.Fatalf("devices = %d, want 4", n)
	}
}

// TestLoadFiftyAgentsOneMinute is the CI-sized load test: 50 agents report
// once per simulated second for one simulated minute. Time only moves when
// the test advances the fake clock, so the test never sleeps.
func TestLoadFiftyAgentsOneMinute(t *testing.T) {
	if testing.Short() {
		t.Skip("load test skipped in -short mode")
	}
	const (
		agents = 50
		rounds = 60
	)
	r := newRig(t)
	ctx := context.Background()
	fleet, err := sim.Dial(ctx, sim.Options{URL: r.url, Agents: agents, EnrollToken: r.enroll, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer fleet.Close()
	perReport := int64(fleet.SamplesPerReport())
	if perReport != 38 {
		t.Fatalf("SamplesPerReport = %d, want 38 with the default shape", perReport)
	}

	for round := 1; round <= rounds; round++ {
		if err := fleet.Report(ctx, r.clk.Now()); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		r.waitReports(t, int64(round*agents))
		r.clk.Advance(time.Second)
	}
	if err := r.st.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	if err := fleet.Err(); err != nil {
		t.Fatalf("fleet error: %v", err)
	}
	if st := fleet.Stats(); st.Connected != agents || st.Reports != agents*rounds || st.Samples != uint64(agents*rounds*perReport) {
		t.Fatalf("stats = %+v", st)
	}
	for _, id := range fleet.DeviceIDs() {
		if !r.hub.Online(id) {
			t.Fatalf("device %d is not online", id)
		}
		if got, ok := r.st.LatestValue(id, metrics.CPUUsage, ""); !ok || got.TS != t0+int64(rounds-1)*1000 {
			t.Fatalf("device %d: latest cpu.usage = %+v, %v", id, got, ok)
		}
	}
	checks := []struct {
		query string
		want  int64
	}{
		{`SELECT COUNT(*) FROM devices`, agents},
		{`SELECT COUNT(*) FROM devices WHERE grp = 'sim' AND last_seen = 1800000059000`, agents}, // t0 + 59s
		{`SELECT uses FROM enroll_tokens`, agents},
		{`SELECT COUNT(*) FROM device_inventory`, 2 * agents},
		{`SELECT COUNT(*) FROM series`, agents * perReport},
		{`SELECT COUNT(*) FROM samples_raw`, agents * perReport * rounds},
		{`SELECT COUNT(DISTINCT ts) FROM samples_raw`, rounds},
	}
	for _, c := range checks {
		if got := r.count(t, c.query); got != c.want {
			t.Errorf("%s = %d, want %d", c.query, got, c.want)
		}
	}

	// One maintenance pass turns the finished minute into 1-minute rows.
	m := maintenance.New(maintenance.Options{
		Store: r.st, Clock: r.clk, DataDir: t.TempDir(),
		RetentionRaw: 24 * time.Hour, RetentionM1: 168 * time.Hour, RetentionH1: 8760 * time.Hour,
		RetentionAlerts: 2160 * time.Hour, RetentionAudit: 4320 * time.Hour,
	})
	if err := m.Tick(ctx, r.clk.Now()); err != nil {
		t.Fatalf("maintenance tick: %v", err)
	}
	if got := r.count(t, `SELECT COUNT(*) FROM samples_1m WHERE ts = ? AND n = ?`, t0, rounds); got != agents*perReport {
		t.Fatalf("samples_1m rows with n = %d: %d, want %d", rounds, got, agents*perReport)
	}
	if got := r.count(t, `SELECT COUNT(*) FROM samples_1m`); got != agents*perReport {
		t.Fatalf("samples_1m = %d rows, want %d", got, agents*perReport)
	}
}
