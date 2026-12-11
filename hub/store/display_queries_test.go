package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func seedDisplayDevice(t *testing.T, st *Store) {
	t.Helper()
	displayExec(t, st, `INSERT INTO devices(id, name, token_hash, last_seen, created_at) VALUES (5, 'edge-1', 'h5', 9000, 100)`)
}

func TestListExpiryProbes(t *testing.T) {
	st, _ := openDisplayStore(t)
	seedDisplayDevice(t, st)
	displayExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, runner, enabled, last_value, created_at) VALUES
		(1, 5,    'api cert',     'tls',    'api.example.test:443', 'agent', 1, 12.5, 1),
		(2, NULL, 'example.test', 'domain', 'example.test',         'hub',   1, 200,  1),
		(3, 5,    'disabled',     'tls',    'x.example.test:443',   'agent', 0, 3,    1),
		(4, 5,    'never ran',    'tls',    'y.example.test:443',   'agent', 1, NULL, 1),
		(5, 5,    'http',         'http',   'https://example.test', 'agent', 1, 1,    1)`)

	got, err := st.ListExpiryProbes(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	want := []ExpiryProbe{
		{ID: 1, DeviceID: 5, Name: "api cert", Kind: "tls", DaysLeft: 12.5},
		{ID: 2, DeviceID: 0, Name: "example.test", Kind: "domain", DaysLeft: 200},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestListUnackedFiringAlerts(t *testing.T) {
	st, _ := openDisplayStore(t)
	seedDisplayDevice(t, st)
	displayExec(t, st, `INSERT INTO alerts(id, rule_id, device_id, key, kind, severity, title, detail, value, fired_at, resolved_at, acked_by, acked_at) VALUES
		(1, 1, 5, 'rule:1:dev:5:',  'metric',  'warning',  'CPU high',  'cpu.usage 95', 95,   1000, NULL, '',      NULL),
		(2, 2, 5, 'rule:2:dev:5:',  'metric',  'critical', 'Mem high',  'acked',        91,   2000, NULL, 'alice', 2500),
		(3, 3, 5, 'rule:3:dev:5:/', 'metric',  'warning',  'Disk full', 'resolved',     92,   3000, 3500, '',      NULL),
		(4, NULL, 5, 'offline:dev:5', 'offline', 'critical', 'Offline', 'no reports',   NULL, 4000, NULL, '',      NULL),
		(5, NULL, NULL, 'probe:9',    'probe',   'warning',  'Hub probe', 'failed',     NULL, 3000, NULL, '',      NULL)`)

	got, err := st.ListUnackedFiringAlerts(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 3 || got[0].ID != 4 || got[1].ID != 5 || got[2].ID != 1 {
		t.Fatalf("got %+v, want alerts 4, 5, 1", got)
	}
	if got[1].DeviceID != 0 || got[1].Title != "Hub probe" || got[1].Value != nil {
		t.Errorf("alert without a device: %+v", got[1])
	}
	got = []OpenAlert{got[0], got[2]}
	if got[0].Value != nil || got[0].Severity != "critical" || got[0].DeviceID != 5 || got[0].FiredAt != 4000 {
		t.Errorf("alert 4: %+v", got[0])
	}
	if got[1].Value == nil || *got[1].Value != 95 || got[1].Title != "CPU high" || got[1].Detail != "cpu.usage 95" {
		t.Errorf("alert 1: %+v", got[1])
	}
}

func TestOfflineIntervals(t *testing.T) {
	st, _ := openDisplayStore(t)
	seedDisplayDevice(t, st)
	displayExec(t, st, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (6, 'other', 'h6', 100)`)
	displayExec(t, st, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES
		(NULL, 5, 'offline:dev:5', 'offline', 'critical', 't', 'd', 100,  200),
		(NULL, 5, 'offline:dev:5', 'offline', 'critical', 't', 'd', 1000, 2000),
		(NULL, 5, 'offline:dev:5', 'offline', 'critical', 't', 'd', 5000, NULL),
		(NULL, 6, 'offline:dev:6', 'offline', 'critical', 't', 'd', 1100, 1200),
		(1,    5, 'rule:1:dev:5:', 'metric',  'warning',  't', 'd', 1100, 1200)`)

	cases := []struct {
		name     string
		from, to int64
		want     []DownInterval
	}{
		{"window covers resolved and ongoing", 500, 6000, []DownInterval{{1000, 2000}, {5000, 0}}},
		{"window before ongoing", 500, 3000, []DownInterval{{1000, 2000}}},
		{"partial overlap is returned unclipped", 1500, 1600, []DownInterval{{1000, 2000}}},
		{"interval ending exactly at window start is excluded", 2000, 3000, []DownInterval{}},
		{"interval starting exactly at window end is excluded", 300, 1000, []DownInterval{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := st.OfflineIntervals(context.Background(), 5, tc.from, tc.to)
			if err != nil {
				t.Fatalf("query: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("got %+v, want %+v", got, tc.want)
				}
			}
		})
	}
}

func TestProbeHourly(t *testing.T) {
	st, _ := openDisplayStore(t)
	displayExec(t, st, `INSERT INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms) VALUES
		(1, 3600000, 60, 60, 10), (1, 7200000, 30, 60, 10), (1, 10800000, 0, 60, 10), (2, 7200000, 1, 1, 10)`)
	got, err := st.ProbeHourly(context.Background(), 1, 3600000, 10800000)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	want := []ProbeHour{{3600000, 60, 60}, {7200000, 30, 60}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestStatusDeviceState(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	seedDisplayDevice(t, st)

	got, err := st.StatusDeviceState(ctx, 5)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if *got != (StatusDeviceState{ID: 5, LastSeen: 9000, CreatedAt: 100, OfflineFiring: false}) {
		t.Fatalf("got %+v", *got)
	}

	displayExec(t, st, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at) VALUES
		(NULL, 5, 'offline:dev:5', 'offline', 'critical', 't', 'd', 9500)`)
	got, _ = st.StatusDeviceState(ctx, 5)
	if !got.OfflineFiring {
		t.Fatalf("OfflineFiring = false with an unresolved offline alert")
	}

	if _, err := st.StatusDeviceState(ctx, 404); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device: err = %v", err)
	}
}

func TestStatusProbeState(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	seedDisplayDevice(t, st)
	displayExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, enabled, last_ok, created_at) VALUES
		(1, 5, 'never', 'http', 'https://a.example.test', 1, NULL, 10),
		(2, 5, 'ok',    'http', 'https://b.example.test', 1, 1,    20),
		(3, 5, 'bad',   'http', 'https://c.example.test', 0, 0,    30)`)
	displayExec(t, st, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at) VALUES
		(NULL, 5, 'probe:3', 'probe', 'warning', 't', 'd', 100)`)

	p1, err := st.StatusProbeState(ctx, 1)
	if err != nil || p1.LastOK != nil || !p1.Enabled || p1.AlertFiring || p1.CreatedAt != 10 {
		t.Fatalf("probe 1: %+v, %v", p1, err)
	}
	p2, err := st.StatusProbeState(ctx, 2)
	if err != nil || p2.LastOK == nil || !*p2.LastOK || p2.AlertFiring {
		t.Fatalf("probe 2: %+v, %v", p2, err)
	}
	p3, err := st.StatusProbeState(ctx, 3)
	if err != nil || p3.LastOK == nil || *p3.LastOK || p3.Enabled || !p3.AlertFiring {
		t.Fatalf("probe 3: %+v, %v", p3, err)
	}
	if _, err := st.StatusProbeState(ctx, 404); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing probe: err = %v", err)
	}
}

// queryPlan returns the EXPLAIN QUERY PLAN details of query, one per line.
func queryPlan(t *testing.T, st *Store, query string, args ...any) string {
	t.Helper()
	rows, err := st.Reader().Query(`EXPLAIN QUERY PLAN `+query, args...)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatalf("explain row: %v", err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("explain rows: %v", err)
	}
	return strings.Join(plan, "\n")
}

// The display queries run per status page item and per attention refresh;
// none may scan the retained alert history or sort in a temporary b-tree.
func TestDisplayQueriesUseIndexes(t *testing.T) {
	st, _ := openDisplayStore(t)
	cases := []struct {
		name, query, want string
		args              []any
	}{
		{"OfflineIntervals", offlineIntervalsSQL, "SEARCH alerts USING INDEX alerts_key_fired (key=? AND fired_at<?)",
			[]any{"offline:dev:1", 2, 1}},
		{"ListUnackedFiringAlerts", unackedFiringAlertsSQL, "SCAN alerts USING INDEX alerts_open_fired", nil},
		{"ListStatusIncidents", statusIncidentsListSQL, "SEARCH status_incidents USING INDEX status_incidents_page (page_id=?)",
			[]any{1, 0, 0, 20}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := queryPlan(t, st, tc.query, tc.args...)
			if !strings.Contains(plan, tc.want) || strings.Contains(plan, "TEMP B-TREE") {
				t.Fatalf("plan:\n%s\nwant %q and no temporary b-tree", plan, tc.want)
			}
		})
	}
}
