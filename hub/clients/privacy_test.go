package clients_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/alert"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/dashboard"
	"github.com/tsix2019/omniviewplus/hub/deep"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	privMAC  = "a4:83:e7:12:34:56"
	privHost = "alice-iphone-secret"
)

// seedClients creates a router with one ordinary and two per-client series
// and a clients snapshot.
func seedClients(t *testing.T, env *hubtest.Env) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := env.Store.CreateDevice(ctx, "router", "", "hash-router-priv", "")
	if err != nil {
		t.Fatal(err)
	}
	now := env.Clock.Now().UnixMilli()
	env.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "cpu.usage", TS: now, Value: 3},
		{DeviceID: id, Metric: "client.rx_bps", Label: privMAC, TS: now, Value: 1e6},
		{DeviceID: id, Metric: "client.rx_total", Label: privMAC, TS: now, Value: 7e8},
	})
	if err := env.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	snap := `{"clients":[{"mac":"` + privMAC + `","ip":"192.168.1.23","hostname":"` + privHost + `"}],"total":1}`
	if err := env.Store.SaveInventory(ctx, id, "clients", []byte(snap)); err != nil {
		t.Fatal(err)
	}
	return id
}

// ensureDeepRoutes registers the snapshot route unless hubtest already did:
// a registered route rejects an unknown kind with 400 before looking at the
// device; an unregistered path gives 404.
func ensureDeepRoutes(env *hubtest.Env) {
	if env.DoRaw(auth.RoleAdmin, http.MethodGet, "/api/v1/devices/1/snapshots/no-such-kind", nil).Status == http.StatusNotFound {
		deep.New(env.Store, nil, env.Clock).RegisterRoutes(env.Server)
	}
}

// ensureAlertRoutes registers the alert routes unless hubtest already did.
func ensureAlertRoutes(env *hubtest.Env) {
	if env.DoRaw(auth.RoleViewer, http.MethodGet, "/api/v1/rules", nil).Status == http.StatusNotFound {
		alert.NewEngine(env.Store, env.Ingest, notify.NewDispatcher(env.Store, env.Secret, env.Clock), env.Bus, env.Clock, "").RegisterRoutes(env.Server)
	}
}

func assertNoClientData(t *testing.T, what string, body []byte) {
	t.Helper()
	s := string(body)
	for _, secret := range []string{privMAC, privHost, "client.rx", "client.tx"} {
		if strings.Contains(s, secret) {
			t.Errorf("%s leaks %q:\n%s", what, secret, s)
		}
	}
}

func TestGenericEndpointsNeverShowClientData(t *testing.T) {
	env := hubtest.New(t)
	ensureDeepRoutes(env)
	id := seedClients(t, env)
	paths := []string{
		"/api/v1/overview",
		fmt.Sprintf("/api/v1/devices/%d", id),
		fmt.Sprintf("/api/v1/devices/%d/series", id),
		fmt.Sprintf("/api/v1/devices/%d/metrics?metric=client.rx_bps&metric=cpu.usage", id),
		"/api/v1/metrics?metric=client.rx_bps",
		fmt.Sprintf("/api/v1/devices/%d/inventory", id),
	}
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin, hubtest.ReadOnly} {
		for _, p := range paths {
			r := env.Do(role, http.MethodGet, p, nil)
			if r.Status != http.StatusOK {
				t.Fatalf("%s GET %s = %d %s", role, p, r.Status, r.Body)
			}
			assertNoClientData(t, string(role)+" GET "+p, r.Body)
		}
		// Guard against a vacuous test: the ordinary series is there.
		if r := env.Do(role, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d", id), nil); !strings.Contains(string(r.Body), "cpu.usage") {
			t.Fatalf("device detail lacks cpu.usage; the scan would prove nothing:\n%s", r.Body)
		}
		r := env.Do(role, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/snapshots/clients", id), nil)
		if r.Status != http.StatusBadRequest || r.ErrorCode() != "bad_request" {
			t.Errorf("%s GET snapshots/clients = %d %s", role, r.Status, r.Body)
		}
		assertNoClientData(t, string(role)+" GET snapshots/clients", r.Body)
	}
}

// A viewer watching a router's live view over the event stream gets the
// ordinary samples of each report, but never a per-client sample, and no
// notice that a clients snapshot arrived (preflight A18). This drives the
// real GET /api/v1/stream route, the bridge ingest calls for every report
// and the snapshot publisher ingest calls for every snapshot.
func TestViewerStreamNeverCarriesClientData(t *testing.T) {
	env := hubtest.New(t)
	id := seedClients(t, env)
	bridge := stream.NewBridge(env.Bus, env.Clock)
	publish := deep.SnapshotPublisher(env.Bus)

	srv := httptest.NewServer(env.Handler)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel) // runs before srv.Close, so Close need not wait for the stream
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/stream?topics=%s", srv.URL, stream.DeviceTopic(id)), nil)
	req.Header.Set("Authorization", "Bearer "+env.Token(auth.RoleViewer))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("viewer GET /api/v1/stream = %d %s", resp.StatusCode, body)
	}
	rd := bufio.NewReader(resp.Body)
	frame := func() string {
		var lines []string
		for {
			line, err := rd.ReadString('\n')
			if errors.Is(err, io.EOF) && len(lines) == 0 && line == "" {
				t.Fatal("the stream ended")
			}
			if err != nil {
				t.Fatalf("read stream: %v (got %q so far)", err, lines)
			}
			if line = strings.TrimRight(line, "\n"); line == "" {
				return strings.Join(lines, "\n")
			}
			lines = append(lines, line)
		}
	}
	// ": ok" is written after subscribing, so nothing published below is missed.
	if got := frame(); got != ": ok" {
		t.Fatalf("first frame = %q", got)
	}

	ts := env.Clock.Now().UnixMilli()
	bridge.OnReport(id, ts, []*ovpv1.Sample{
		{Metric: "cpu.usage", Value: 12},
		{Metric: "client.rx_bps", Label: privMAC, Value: 1e6},
		{Metric: "client.tx_bps", Label: privMAC, Value: 2e5},
		{Metric: "client.rx_total", Label: privMAC, Value: 7e8},
	})
	publish(id, "clients", ts)
	publish(id, "smart", ts) // the last event: everything before it has been written

	var frames []string
	for {
		f := frame()
		frames = append(frames, f)
		if strings.Contains(f, `"kind":"smart"`) {
			break
		}
	}
	all := strings.Join(frames, "\n\n")
	if !strings.Contains(all, "event: metrics") || !strings.Contains(all, "cpu.usage") {
		t.Fatalf("the stream lacks the ordinary metrics event; the scan would prove nothing:\n%s", all)
	}
	assertNoClientData(t, "viewer event stream", []byte(all))
	if strings.Contains(all, "client.") || strings.Contains(all, `"kind":"clients"`) {
		t.Errorf("viewer event stream carries client data:\n%s", all)
	}
}

func TestAlertRulesCannotUseClientMetrics(t *testing.T) {
	env := hubtest.New(t)
	ensureAlertRoutes(env)
	rule := func(kind, metric string) map[string]any {
		r := map[string]any{
			"name": "busy client", "scope_type": "global", "scope_value": "", "kind": kind,
			"metric": metric, "label": "*", "op": ">", "threshold": 1e6, "duration_sec": 60,
			"severity": "warning", "repeat_sec": 1800, "channel_ids": []int64{}, "enabled": true,
		}
		if kind == "anomaly" {
			r["threshold"], r["duration_sec"] = 3, 900
		}
		return r
	}
	for _, kind := range []string{"metric", "anomaly"} {
		// Control: the same body with an ordinary metric is accepted, so the
		// rejection below is about the metric and nothing else.
		created := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/rules", rule(kind, "net.rx_bps"))
		if created.Status >= 300 {
			t.Fatalf("%s control rule rejected: %d %s", kind, created.Status, created.Body)
		}
		var got struct {
			ID int64 `json:"id"`
		}
		created.JSON(&got)

		for _, metric := range []string{"client.rx_bps", "client.tx_total"} {
			r := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/rules", rule(kind, metric))
			if r.Status != http.StatusBadRequest || r.ErrorCode() != "bad_request" || !strings.Contains(string(r.Body), "client traffic") {
				t.Errorf("POST %s rule on %s = %d %s; want 400 mentioning client traffic", kind, metric, r.Status, r.Body)
			}
			// An existing rule cannot be switched to a client metric either.
			r = env.Do(auth.RoleOperator, http.MethodPut, fmt.Sprintf("/api/v1/rules/%d", got.ID), rule(kind, metric))
			if r.Status != http.StatusBadRequest || !strings.Contains(string(r.Body), "client traffic") {
				t.Errorf("PUT %s rule to %s = %d %s; want 400 mentioning client traffic", kind, metric, r.Status, r.Body)
			}
		}
	}
	list := env.Do(auth.RoleViewer, http.MethodGet, "/api/v1/rules", nil)
	assertNoClientData(t, "viewer GET /api/v1/rules", list.Body)
}

// Viewers may create dashboards, and shared ones are shown to every user:
// no widget may chart a per-client metric (preflight A12).
func TestDashboardsCannotUseClientMetrics(t *testing.T) {
	env := hubtest.New(t)
	if env.DoRaw(auth.RoleViewer, http.MethodGet, "/api/v1/dashboards", nil).Status == http.StatusNotFound {
		dashboard.RegisterRoutes(env.Server, env.Store, env.Clock)
	}
	board := func(metric string) map[string]any {
		return map[string]any{
			"name": "router", "shared": true,
			"layout": map[string]any{"cols": 12, "widgets": []any{map[string]any{
				"id": "w1", "x": 0, "y": 0, "w": 6, "h": 4, "type": "chart", "title": "",
				"options": map[string]any{"devices": []int64{1}, "metric": metric, "label": privMAC, "range": "24h", "stat": "avg"},
			}}},
		}
	}
	if r := env.Do(auth.RoleViewer, http.MethodPost, "/api/v1/dashboards", board("net.rx_bps")); r.Status >= 300 {
		t.Fatalf("control dashboard rejected: %d %s", r.Status, r.Body)
	}
	r := env.Do(auth.RoleViewer, http.MethodPost, "/api/v1/dashboards", board("client.rx_bps"))
	if r.Status != http.StatusBadRequest || r.ErrorCode() != "bad_request" || !strings.Contains(string(r.Body), "client traffic") {
		t.Errorf("dashboard with a client widget = %d %s; want 400 mentioning client traffic", r.Status, r.Body)
	}
}
