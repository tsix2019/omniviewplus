package traffic_test

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/traffic"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type cycleBody struct {
	CycleStart int64  `json:"cycle_start"`
	CycleEnd   *int64 `json:"cycle_end"`
	RXBytes    int64  `json:"rx_bytes"`
	TXBytes    int64  `json:"tx_bytes"`
	AdjRXBytes int64  `json:"adj_rx_bytes"`
	AdjTXBytes int64  `json:"adj_tx_bytes"`
	UsedBytes  int64  `json:"used_bytes"`
}

type statusBody struct {
	Configured bool `json:"configured"`
	Plan       *struct {
		Iface      string `json:"iface"`
		CycleKind  string `json:"cycle_kind"`
		CycleDay   int    `json:"cycle_day"`
		CycleDays  int    `json:"cycle_days"`
		AnchorAt   int64  `json:"anchor_at"`
		TZ         string `json:"tz"`
		QuotaBytes int64  `json:"quota_bytes"`
		Direction  string `json:"direction"`
		ExpiresAt  *int64 `json:"expires_at"`
		Price      string `json:"price"`
		UpdatedAt  int64  `json:"updated_at"`
	} `json:"plan"`
	Usage *struct {
		cycleBody
		QuotaPct *float64 `json:"quota_pct"`
		DaysLeft *float64 `json:"days_left"`
	} `json:"usage"`
}

type historyBody struct {
	Items      []cycleBody `json:"items"`
	NextCursor *string     `json:"next_cursor"`
}

// newTrafficAPI builds the shared route-test environment (hub/hubtest), adds a
// ledger with its routes and one device. hubtest has no device helper, so the
// device is created through the store here.
func newTrafficAPI(t *testing.T) (*hubtest.Env, *traffic.Ledger, int64) {
	t.Helper()
	env := hubtest.New(t)
	ctx := context.Background()
	l, err := traffic.NewLedger(ctx, env.Store, env.Clock)
	if err != nil {
		t.Fatal(err)
	}
	// Routes may be registered on env.Server until the first request is sent.
	l.RegisterRoutes(env.Server)
	dev, err := env.Store.CreateDevice(ctx, "vps-1", "", "p2-03-traffic-token-hash", "")
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	return env, l, dev
}

func totals(rx, tx float64) []*ovpv1.Sample {
	return []*ovpv1.Sample{
		{Metric: "net.rx_total", Label: "", Value: rx},
		{Metric: "net.tx_total", Label: "", Value: tx},
	}
}

// call sends the request as the role and requires the status. env.Do itself
// checks path, method, status and body against proto/openapi.yaml (t.Errorf).
func call(t *testing.T, env *hubtest.Env, role auth.Role, method, path string, body any, wantStatus int) *hubtest.Response {
	t.Helper()
	r := env.Do(role, method, path, body)
	if r.Status != wantStatus {
		t.Fatalf("%s %s as %q = %d %s, want %d", method, path, role, r.Status, r.Body, wantStatus)
	}
	return r
}

// auditCount counts the audit entries with the action and target.
func auditCount(t *testing.T, env *hubtest.Env, action, target string) int {
	t.Helper()
	var n int
	if err := env.Store.Reader().QueryRow(
		`SELECT COUNT(*) FROM audit_log WHERE action = ? AND target = ?`, action, target).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTrafficRoutesFlowAndContract(t *testing.T) {
	env, l, dev := newTrafficAPI(t)
	base := fmt.Sprintf("/api/v1/devices/%d/traffic", dev)
	now := env.Clock.Now().UnixMilli()

	var st statusBody
	call(t, env, auth.RoleViewer, "GET", base, nil, 200).JSON(&st)
	if st.Configured || st.Plan != nil || st.Usage != nil {
		t.Fatalf("unconfigured device: %+v", st)
	}
	var hist historyBody
	call(t, env, auth.RoleViewer, "GET", base+"/history", nil, 200).JSON(&hist)
	if hist.Items == nil || len(hist.Items) != 0 || hist.NextCursor != nil {
		t.Fatalf("history of unconfigured device = %+v (items must be [], not null)", hist)
	}

	expires := now + 10*24*3600*1000
	st = statusBody{}
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{
		"cycle_kind": "manual", "quota_bytes": 1200, "expires_at": expires, "price": "$5/mo", "tz": "Asia/Shanghai",
	}, 200).JSON(&st)
	if !st.Configured || st.Plan == nil || st.Usage == nil {
		t.Fatalf("PUT response: %+v", st)
	}
	p := st.Plan
	if p.CycleKind != "manual" || p.CycleDay != 1 || p.CycleDays != 30 || p.AnchorAt != now || p.TZ != "Asia/Shanghai" ||
		p.QuotaBytes != 1200 || p.Direction != "both" || p.ExpiresAt == nil || *p.ExpiresAt != expires ||
		p.Price != "$5/mo" || p.Iface != "" || p.UpdatedAt != now {
		t.Fatalf("plan = %+v", *p)
	}
	u := st.Usage
	if u.CycleStart != now || u.CycleEnd != nil || u.UsedBytes != 0 || u.QuotaPct == nil || *u.QuotaPct != 0 ||
		u.DaysLeft == nil || *u.DaysLeft != 10 {
		t.Fatalf("usage = %+v", *u)
	}

	// Before anything is recorded, the history already starts with the
	// current cycle.
	hist = historyBody{}
	call(t, env, auth.RoleViewer, "GET", base+"/history", nil, 200).JSON(&hist)
	if len(hist.Items) != 1 || hist.Items[0].CycleStart != now || hist.Items[0].CycleEnd != nil ||
		hist.Items[0].UsedBytes != 0 || hist.NextCursor != nil {
		t.Fatalf("history of a new plan = %+v", hist)
	}

	// RunRecorder is not running here: Flush (export_test.go) writes the
	// queue after each report, so the first one sets the baseline.
	for i, tot := range [][2]float64{{1000, 1000}, {1250, 1050}} {
		l.Observe(dev, now+int64(i+1)*1000, totals(tot[0], tot[1]))
		if err := l.Flush(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	st = statusBody{}
	call(t, env, auth.RoleViewer, "GET", base, nil, 200).JSON(&st)
	if st.Usage.RXBytes != 250 || st.Usage.TXBytes != 50 || st.Usage.UsedBytes != 300 || *st.Usage.QuotaPct != 25 {
		t.Fatalf("usage after traffic = %+v", *st.Usage)
	}

	st = statusBody{}
	call(t, env, auth.RoleOperator, "POST", base+"/calibrate", map[string]any{"used_bytes": 600}, 200).JSON(&st)
	if st.Usage.UsedBytes != 600 || *st.Usage.QuotaPct != 50 || st.Usage.AdjRXBytes != 250 || st.Usage.AdjTXBytes != 50 {
		t.Fatalf("usage after calibrate = %+v", *st.Usage)
	}

	env.Clock.Advance(time.Hour)
	resetAt := env.Clock.Now().UnixMilli()
	st = statusBody{}
	call(t, env, auth.RoleOperator, "POST", base+"/reset", nil, 200).JSON(&st)
	if st.Plan.AnchorAt != resetAt || st.Usage.CycleStart != resetAt || st.Usage.UsedBytes != 0 {
		t.Fatalf("after reset: %+v / %+v", *st.Plan, *st.Usage)
	}

	hist = historyBody{}
	call(t, env, auth.RoleViewer, "GET", base+"/history", nil, 200).JSON(&hist)
	if len(hist.Items) != 2 || hist.NextCursor != nil {
		t.Fatalf("history = %+v", hist)
	}
	cur, old := hist.Items[0], hist.Items[1]
	if cur.CycleStart != resetAt || cur.CycleEnd != nil || cur.UsedBytes != 0 {
		t.Fatalf("current cycle in history = %+v", cur)
	}
	if old.CycleStart != now || old.CycleEnd == nil || *old.CycleEnd != resetAt || old.UsedBytes != 600 || old.RXBytes != 250 {
		t.Fatalf("previous cycle in history = %+v", old)
	}

	// Pagination: one item per page, cursor = cycle_start of the last item.
	hist = historyBody{}
	call(t, env, auth.RoleViewer, "GET", base+"/history?limit=1", nil, 200).JSON(&hist)
	if len(hist.Items) != 1 || hist.Items[0].CycleStart != resetAt || hist.NextCursor == nil || *hist.NextCursor != strconv.FormatInt(resetAt, 10) {
		t.Fatalf("page 1 = %+v", hist)
	}
	page2 := historyBody{}
	call(t, env, auth.RoleViewer, "GET", base+"/history?limit=1&cursor="+*hist.NextCursor, nil, 200).JSON(&page2)
	if len(page2.Items) != 1 || page2.Items[0].CycleStart != now || *page2.Items[0].CycleEnd != resetAt || page2.NextCursor != nil {
		t.Fatalf("page 2 = %+v", page2)
	}

	call(t, env, auth.RoleOperator, "DELETE", base, nil, 204)
	st = statusBody{}
	call(t, env, auth.RoleViewer, "GET", base, nil, 200).JSON(&st)
	if st.Configured {
		t.Fatal("plan still configured after DELETE")
	}
}

func TestTrafficRoutesRoles(t *testing.T) {
	env, _, dev := newTrafficAPI(t)
	base := fmt.Sprintf("/api/v1/devices/%d/traffic", dev)
	plan := map[string]any{"cycle_kind": "manual"}
	routes := []struct {
		method, path string
		body         any
		operatorOnly bool
	}{
		{"PUT", base, plan, true},
		{"GET", base, nil, false},
		{"GET", base + "/history", nil, false},
		{"POST", base + "/calibrate", map[string]any{"used_bytes": 1}, true},
		{"POST", base + "/reset", nil, true},
		{"DELETE", base, nil, true},
	}
	// The callers that change nothing come first, so the operator's PUT and
	// DELETE run last. Do checks every response, the 401s and 403s included,
	// against openapi.yaml.
	for _, role := range []auth.Role{hubtest.Anonymous, auth.RoleViewer, hubtest.ReadOnly, auth.RoleOperator} {
		for _, rt := range routes {
			r := env.Do(role, rt.method, rt.path, rt.body)
			switch {
			case role == hubtest.Anonymous:
				if r.Status != http.StatusUnauthorized {
					t.Errorf("anonymous %s %s = %d, want 401", rt.method, rt.path, r.Status)
				}
			case role == auth.RoleViewer && rt.operatorOnly:
				if r.Status != http.StatusForbidden {
					t.Errorf("viewer %s %s = %d, want 403", rt.method, rt.path, r.Status)
				}
			case role == hubtest.ReadOnly && rt.method != "GET":
				// The read-scope token belongs to the admin: only the scope stops it.
				if r.Status != http.StatusForbidden {
					t.Errorf("read-only token %s %s = %d, want 403", rt.method, rt.path, r.Status)
				}
			default:
				if r.Status < 200 || r.Status > 299 {
					t.Errorf("%s %s %s = %d %s, want 2xx", role, rt.method, rt.path, r.Status, r.Body)
				}
			}
		}
	}
}

func TestTrafficRoutesValidation(t *testing.T) {
	env, _, dev := newTrafficAPI(t)
	base := fmt.Sprintf("/api/v1/devices/%d/traffic", dev)
	future := env.Clock.Now().UnixMilli() + 1000

	bad := map[string]map[string]any{
		"missing cycle_kind":    {"quota_bytes": 1},
		"unknown cycle_kind":    {"cycle_kind": "weekly"},
		"cycle_day too large":   {"cycle_kind": "monthly", "cycle_day": 32},
		"cycle_day negative":    {"cycle_kind": "monthly", "cycle_day": -1},
		"cycle_days too large":  {"cycle_kind": "days", "cycle_days": 367},
		"unknown tz":            {"cycle_kind": "monthly", "tz": "Mars/Olympus"},
		"tz Local":              {"cycle_kind": "monthly", "tz": "Local"},
		"tz path variant":       {"cycle_kind": "monthly", "tz": "Asia//Shanghai"},
		"tz too long":           {"cycle_kind": "monthly", "tz": strings.Repeat("A", 65)},
		"negative quota":        {"cycle_kind": "manual", "quota_bytes": -1},
		"quota above 2^53":      {"cycle_kind": "manual", "quota_bytes": int64(1)<<53 + 1},
		"unknown direction":     {"cycle_kind": "manual", "direction": "sum"},
		"anchor in future":      {"cycle_kind": "manual", "anchor_at": future},
		"negative anchor":       {"cycle_kind": "manual", "anchor_at": -1},
		"negative expires_at":   {"cycle_kind": "manual", "expires_at": -5},
		"unknown field":         {"cycle_kind": "manual", "colour": "red"},
		"iface over 128 bytes":  {"cycle_kind": "manual", "iface": strings.Repeat("e", 129)},
		"price over 64 bytes":   {"cycle_kind": "manual", "price": strings.Repeat("$", 65)},
		"price over 64 (UTF-8)": {"cycle_kind": "manual", "price": strings.Repeat("元", 22)},
		// Cleaning must not hide text behind a long run of control characters:
		// an iface cut down to "" would silently mean "all interfaces".
		"iface behind 1024 bidi characters":    {"cycle_kind": "manual", "iface": strings.Repeat("\u2066", 1024) + "eth0"},
		"iface behind 1024 control characters": {"cycle_kind": "manual", "iface": strings.Repeat("\x07", 1024) + "eth0"},
		"price behind 1024 control characters": {"cycle_kind": "manual", "price": strings.Repeat("\u202e", 1024) + "$5"},
	}
	for name, body := range bad {
		if r := env.Do(auth.RoleOperator, "PUT", base, body); r.Status != http.StatusBadRequest {
			t.Errorf("PUT %s = %d %s, want 400", name, r.Status, r.Body)
		}
	}
	if n := auditCount(t, env, "traffic.update", fmt.Sprintf("device:%d", dev)); n != 0 {
		t.Errorf("%d traffic.update audit entries for rejected PUTs", n)
	}

	// Unknown device and malformed id (404, like every other {id} route).
	for _, path := range []string{"/api/v1/devices/999999/traffic", "/api/v1/devices/999999/traffic/history"} {
		call(t, env, auth.RoleViewer, "GET", path, nil, 404)
	}
	call(t, env, auth.RoleOperator, "PUT", "/api/v1/devices/999999/traffic", map[string]any{"cycle_kind": "manual"}, 404)
	call(t, env, auth.RoleOperator, "DELETE", "/api/v1/devices/999999/traffic", nil, 404)
	call(t, env, auth.RoleViewer, "GET", "/api/v1/devices/abc/traffic", nil, 404)
	call(t, env, auth.RoleViewer, "GET", "/api/v1/devices/0/traffic", nil, 404)

	// No plan yet.
	call(t, env, auth.RoleOperator, "POST", base+"/calibrate", map[string]any{"used_bytes": 1}, 404)
	call(t, env, auth.RoleOperator, "POST", base+"/reset", nil, 404)
	call(t, env, auth.RoleOperator, "DELETE", base, nil, 404)

	// Monthly plans cannot be reset; calibration input is validated.
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{"cycle_kind": "monthly", "cycle_day": 31}, 200)
	call(t, env, auth.RoleOperator, "POST", base+"/reset", nil, 409)
	call(t, env, auth.RoleOperator, "POST", base+"/calibrate", map[string]any{"used_bytes": -1}, 400)
	call(t, env, auth.RoleOperator, "POST", base+"/calibrate", map[string]any{}, 400)
	call(t, env, auth.RoleOperator, "POST", base+"/calibrate", map[string]any{"used_bytes": int64(1)<<53 + 1}, 400)
	call(t, env, auth.RoleOperator, "POST", base+"/calibrate", map[string]any{"used_bytes": 1, "extra": 1}, 400)
	call(t, env, auth.RoleViewer, "GET", base+"/history?limit=0", nil, 400)
	call(t, env, auth.RoleViewer, "GET", base+"/history?limit=201", nil, 400)
	call(t, env, auth.RoleViewer, "GET", base+"/history?cursor=abc", nil, 400)

	// The largest accepted value is 2^53.
	var st statusBody
	call(t, env, auth.RoleOperator, "POST", base+"/calibrate", map[string]any{"used_bytes": int64(1) << 53}, 200).JSON(&st)
	if st.Usage.UsedBytes != 1<<53 {
		t.Fatalf("used_bytes after calibrating to 2^53 = %d", st.Usage.UsedBytes)
	}
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{"cycle_kind": "monthly", "quota_bytes": int64(1) << 53}, 200)
}

// iface and price are display text (decision D2): control and bidi
// characters and surrounding spaces are removed before they are stored.
func TestTrafficPutCleansFreeText(t *testing.T) {
	env, _, dev := newTrafficAPI(t)
	base := fmt.Sprintf("/api/v1/devices/%d/traffic", dev)

	var st statusBody
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{
		"cycle_kind": "manual", "iface": " eth‮0\x07 ", "price": "⁦$5⁩/mo\r\n",
	}, 200).JSON(&st)
	if st.Plan.Iface != "eth0" || st.Plan.Price != "$5/mo" {
		t.Fatalf("iface %q, price %q; want eth0, $5/mo", st.Plan.Iface, st.Plan.Price)
	}
	st = statusBody{}
	call(t, env, auth.RoleViewer, "GET", base, nil, 200).JSON(&st)
	if st.Plan.Iface != "eth0" || st.Plan.Price != "$5/mo" {
		t.Fatalf("stored iface %q, price %q", st.Plan.Iface, st.Plan.Price)
	}
	// Up to 1024 bytes of raw input are cleaned, not refused.
	st = statusBody{}
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{
		"cycle_kind": "manual", "iface": strings.Repeat("\x07", 1020) + "eth0",
	}, 200).JSON(&st)
	if st.Plan.Iface != "eth0" {
		t.Fatalf("iface after 1020 control characters = %q, want eth0", st.Plan.Iface)
	}
	// Exactly at the byte limits after cleaning.
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{
		"cycle_kind": "manual", "iface": strings.Repeat("e", 128), "price": strings.Repeat("$", 64) + "‮",
	}, 200)
}

// Every change is in the audit log with the device as its target.
func TestTrafficRoutesAudit(t *testing.T) {
	env, _, dev := newTrafficAPI(t)
	base := fmt.Sprintf("/api/v1/devices/%d/traffic", dev)
	target := fmt.Sprintf("device:%d", dev)

	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{"cycle_kind": "manual", "price": "$5/mo"}, 200)
	call(t, env, auth.RoleOperator, "POST", base+"/calibrate", map[string]any{"used_bytes": 10}, 200)
	call(t, env, auth.RoleOperator, "POST", base+"/reset", nil, 200)
	call(t, env, auth.RoleOperator, "DELETE", base, nil, 204)
	for _, action := range []string{"traffic.update", "traffic.calibrate", "traffic.reset", "traffic.delete"} {
		if n := auditCount(t, env, action, target); n != 1 {
			t.Errorf("%d %s audit entries for %s, want 1", n, action, target)
		}
	}
	// Reads are not audited, and no write fell back to the generic entry.
	var n int
	if err := env.Store.Reader().QueryRow(
		`SELECT COUNT(*) FROM audit_log WHERE action LIKE 'http.%'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d generic http.* audit entries (err %v), want 0", n, err)
	}
}

func TestTrafficPutKeepsAnchorForSameCycleKind(t *testing.T) {
	env, _, dev := newTrafficAPI(t)
	base := fmt.Sprintf("/api/v1/devices/%d/traffic", dev)
	created := env.Clock.Now().UnixMilli()

	var st statusBody
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{"cycle_kind": "manual"}, 200).JSON(&st)
	if st.Plan.AnchorAt != created {
		t.Fatalf("anchor = %d, want %d", st.Plan.AnchorAt, created)
	}

	env.Clock.Advance(48 * time.Hour)
	st = statusBody{}
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{"cycle_kind": "manual", "quota_bytes": 5}, 200).JSON(&st)
	if st.Plan.AnchorAt != created {
		t.Fatalf("editing the quota moved the anchor: %d, want %d", st.Plan.AnchorAt, created)
	}

	later := env.Clock.Now().UnixMilli()
	st = statusBody{}
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{"cycle_kind": "days", "cycle_days": 7}, 200).JSON(&st)
	if st.Plan.AnchorAt != later {
		t.Fatalf("switching cycle kind: anchor = %d, want %d", st.Plan.AnchorAt, later)
	}

	explicit := later - 3600*1000
	st = statusBody{}
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{"cycle_kind": "days", "cycle_days": 7, "anchor_at": explicit}, 200).JSON(&st)
	if st.Plan.AnchorAt != explicit {
		t.Fatalf("explicit anchor ignored: %d, want %d", st.Plan.AnchorAt, explicit)
	}
}
