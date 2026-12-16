package clients_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/clients"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	cMACA = "a4:83:e7:12:34:56"
	cMACB = "3c:22:fb:aa:bb:01"
	cMACC = "b8:27:eb:01:02:03"
)

type clientItem struct {
	Key      string   `json:"key"`
	MAC      string   `json:"mac"`
	IP       string   `json:"ip"`
	Hostname string   `json:"hostname"`
	RxBPS    *float64 `json:"rx_bps"`
	TxBPS    *float64 `json:"tx_bps"`
	RxTotal  float64  `json:"rx_total"`
	TxTotal  float64  `json:"tx_total"`
	LastSeen int64    `json:"last_seen"`
	Active   bool     `json:"active"`
}

type clientList struct {
	MaskMAC   bool         `json:"mask_mac"`
	UpdatedAt int64        `json:"updated_at"`
	Items     []clientItem `json:"items"`
}

type point struct {
	TS  int64   `json:"ts"`
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

type history struct {
	Key  string  `json:"key"`
	From int64   `json:"from"`
	To   int64   `json:"to"`
	Rx   []point `json:"rx"`
	Tx   []point `json:"tx"`
}

func registerClients(env *hubtest.Env) {
	clients.New(clients.Options{Store: env.Store, Secret: env.Secret, Clock: env.Clock, Retention: 720 * time.Hour}).RegisterRoutes(env.Server)
}

// clientsEnv is a hub with the clients routes and one router: client A is
// busy now, client B was last seen ten minutes ago (its rate is no longer
// current), client C more than a day ago (left out of the list).
func clientsEnv(t *testing.T) (*hubtest.Env, int64) {
	t.Helper()
	ctx := context.Background()
	env := hubtest.New(t)
	registerClients(env)
	id, err := env.Store.CreateDevice(ctx, "router", "", "hash-router-c", "")
	if err != nil {
		t.Fatal(err)
	}
	now := env.Clock.Now().UnixMilli()
	tenMin := int64(10 * 60 * 1000)
	day := int64(24 * 3600 * 1000)
	env.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "client.rx_bps", Label: cMACA, TS: now, Value: 1e6},
		{DeviceID: id, Metric: "client.tx_bps", Label: cMACA, TS: now, Value: 1e5},
		{DeviceID: id, Metric: "client.rx_total", Label: cMACA, TS: now, Value: 7e8},
		{DeviceID: id, Metric: "client.tx_total", Label: cMACA, TS: now, Value: 5e7},
		{DeviceID: id, Metric: "client.rx_bps", Label: cMACB, TS: now - tenMin, Value: 5},
		{DeviceID: id, Metric: "client.rx_total", Label: cMACB, TS: now - tenMin, Value: 1.2e8},
		{DeviceID: id, Metric: "client.rx_total", Label: cMACC, TS: now - day - tenMin, Value: 1},
	})
	if err := env.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	saveSnapshot(t, env, id, `{"clients":[{"mac":"`+cMACA+`","ip":"192.168.1.23","hostname":"alice-iphone"},{"mac":"`+cMACB+`","ip":"192.168.1.40","hostname":""}],"total":2}`)
	return env, id
}

func saveSnapshot(t *testing.T, env *hubtest.Env, id int64, doc string) {
	t.Helper()
	if err := env.Store.SaveInventory(context.Background(), id, "clients", []byte(doc)); err != nil {
		t.Fatal(err)
	}
}

func listOf(t *testing.T, env *hubtest.Env, id int64) clientList {
	t.Helper()
	r := env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients", id), nil)
	if r.Status != http.StatusOK {
		t.Fatalf("GET clients = %d %s", r.Status, r.Body)
	}
	var l clientList
	r.JSON(&l)
	return l
}

func TestClientsRequireOperator(t *testing.T) {
	env, id := clientsEnv(t)
	list := fmt.Sprintf("/api/v1/devices/%d/clients", id)
	hist := fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s", id, cMACA)
	for _, p := range []string{list, hist} {
		if r := env.Do(auth.RoleViewer, http.MethodGet, p, nil); r.Status != http.StatusForbidden || r.ErrorCode() != "forbidden" {
			t.Errorf("viewer GET %s = %d %s", p, r.Status, r.Body)
		} else if strings.Contains(string(r.Body), cMACA) || strings.Contains(string(r.Body), "alice") {
			t.Errorf("the 403 body leaks client data: %s", r.Body)
		}
		if r := env.Do(hubtest.Anonymous, http.MethodGet, p, nil); r.Status != http.StatusUnauthorized {
			t.Errorf("anonymous GET %s = %d", p, r.Status)
		}
		for _, role := range []auth.Role{auth.RoleOperator, auth.RoleAdmin} {
			if r := env.Do(role, http.MethodGet, p, nil); r.Status != http.StatusOK {
				t.Errorf("%s GET %s = %d %s", role, p, r.Status, r.Body)
			}
		}
		// Controller decision P5-p: a read-scope token (here an admin's) is
		// refused like for journal logs (D3), so a token handed to an MCP
		// client cannot fetch client data over REST.
		if r := env.Do(hubtest.ReadOnly, http.MethodGet, p, nil); r.Status != http.StatusForbidden || r.ErrorCode() != "read_only_token" {
			t.Errorf("read-only GET %s = %d %s", p, r.Status, r.Body)
		} else if strings.Contains(string(r.Body), cMACA) || strings.Contains(string(r.Body), "alice") {
			t.Errorf("the read_only_token body leaks client data: %s", r.Body)
		}
	}
	if r := env.Do(hubtest.ReadOnly, http.MethodGet, "/api/v1/devices/999/clients", nil); r.ErrorCode() != "read_only_token" {
		t.Errorf("read-only GET of an unknown device = %d %s; the token is refused before the device is looked up", r.Status, r.Body)
	}
}

func TestNewNeedsSecret(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("New without Secret did not panic")
		}
	}()
	clients.New(clients.Options{Store: hubtest.New(t).Store})
}

func TestClientList(t *testing.T) {
	env, id := clientsEnv(t)
	l := listOf(t, env, id)
	if l.MaskMAC || len(l.Items) != 2 {
		t.Fatalf("list = %+v (the client last seen 24h+ ago must be left out)", l)
	}
	a, b := l.Items[0], l.Items[1]
	if a.MAC != cMACA || a.Key != cMACA || a.Hostname != "alice-iphone" || a.IP != "192.168.1.23" || !a.Active ||
		a.RxBPS == nil || *a.RxBPS != 1e6 || a.TxBPS == nil || *a.TxBPS != 1e5 || a.RxTotal != 7e8 || a.TxTotal != 5e7 {
		t.Errorf("first item = %+v", a)
	}
	if b.MAC != cMACB || b.Active || b.RxBPS != nil || b.RxTotal != 1.2e8 {
		t.Errorf("second item = %+v; a rate older than 3 minutes is not current", b)
	}
	if l.UpdatedAt != env.Clock.Now().UnixMilli() {
		t.Errorf("updated_at = %d", l.UpdatedAt)
	}
	if r := env.Do(auth.RoleOperator, http.MethodGet, "/api/v1/devices/999/clients", nil); r.Status != http.StatusNotFound {
		t.Errorf("unknown device = %d", r.Status)
	}
}

// Path ids follow api.ParseID: a malformed id is a 404 like a missing device
// (preflight B4), on both device routes.
func TestClientsMalformedDeviceIDIsNotFound(t *testing.T) {
	env, _ := clientsEnv(t)
	for _, bad := range []string{"01", "+1", "0", "-1", "abc", "9223372036854775808"} {
		for _, p := range []string{"/api/v1/devices/" + bad + "/clients", "/api/v1/devices/" + bad + "/clients/history?key=" + cMACA} {
			if r := env.DoRaw(auth.RoleOperator, http.MethodGet, p, nil); r.Status != http.StatusNotFound || r.ErrorCode() != "not_found" {
				t.Errorf("GET %s = %d %s; want 404 not_found", p, r.Status, r.Body)
			}
		}
	}
}

// What a router sends is shown only after it is cleaned: hostnames and IPs
// from the lease file go through display.Clean (preflight B10), an IP that
// is not an address is dropped, and a series whose label is not a MAC in
// the agent's canonical form is never listed or served.
func TestClientListCleansWhatTheRouterSent(t *testing.T) {
	env, id := clientsEnv(t)
	now := env.Clock.Now().UnixMilli()
	env.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "client.rx_bps", Label: "<b>bad</b>", TS: now, Value: 9e9},
		{DeviceID: id, Metric: "client.rx_bps", Label: "A4:83:E7:12:34:56", TS: now, Value: 9e9},
	})
	if err := env.Store.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("h", 100)
	saveSnapshot(t, env, id, `{"clients":[{"mac":"`+cMACA+`","ip":"192.168.1.23\u0007","hostname":"bob\u202e\u0007phone"},`+
		`{"mac":"`+strings.ToUpper(cMACB)+`","ip":"fe80::1","hostname":"`+long+`"}],"total":2}`)
	l := listOf(t, env, id)
	if len(l.Items) != 2 {
		t.Fatalf("items = %+v; only the two canonical MACs belong in the list", l.Items)
	}
	a, b := l.Items[0], l.Items[1]
	if a.Hostname != "bobphone" || a.IP != "" {
		t.Errorf("first item = %+v; want the hostname cleaned and the IP that is not an address dropped", a)
	}
	if b.MAC != cMACB || b.IP != "fe80::1" || b.Hostname != long[:64] {
		t.Errorf("second item = %+v; the snapshot's MAC is matched case-insensitively and the hostname capped at 64", b)
	}
	for _, key := range []string{"%3Cb%3Ebad%3C%2Fb%3E", "A4:83:E7:12:34:56"} {
		p := fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s", id, key)
		if r := env.Do(auth.RoleOperator, http.MethodGet, p, nil); r.Status != http.StatusNotFound {
			t.Errorf("GET %s = %d %s; want 404", p, r.Status, r.Body)
		}
	}
}

// The list is bounded: at most 256 clients, the busiest first.
func TestClientListIsCapped(t *testing.T) {
	env, id := clientsEnv(t)
	now := env.Clock.Now().UnixMilli()
	var pts []store.SamplePoint
	for i := range 300 {
		mac := fmt.Sprintf("02:00:00:00:%02x:%02x", i/256, i%256)
		pts = append(pts, store.SamplePoint{DeviceID: id, Metric: "client.rx_total", Label: mac, TS: now, Value: float64(i)})
	}
	env.Store.AppendSamples(pts)
	if err := env.Store.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	l := listOf(t, env, id)
	if len(l.Items) != 256 {
		t.Fatalf("%d items; want 256", len(l.Items))
	}
	if l.Items[0].MAC != cMACA {
		t.Errorf("first item = %+v; the active client comes first", l.Items[0])
	}
}

func TestClientHistory(t *testing.T) {
	env, id := clientsEnv(t)
	now := env.Clock.Now().UnixMilli()
	p := fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s&from=%d&to=%d", id, cMACA, now-3_600_000, now+1)
	r := env.Do(auth.RoleOperator, http.MethodGet, p, nil)
	var h history
	r.JSON(&h)
	if h.Key != cMACA || h.From != now-3_600_000 || h.To != now+1 || len(h.Rx) != 1 || h.Rx[0].Avg != 1e6 || len(h.Tx) != 1 || h.Tx[0].Avg != 1e5 {
		t.Errorf("history = %+v", h)
	}
	// Default range: the last 24 hours.
	r = env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s", id, cMACB), nil)
	h = history{}
	r.JSON(&h)
	if h.To != now || h.From != now-24*3_600_000 || h.Rx == nil || h.Tx == nil {
		t.Errorf("default history = %+v; want the last 24 hours and lists, not null", h)
	}
	for q, want := range map[string]int{
		"":                                             http.StatusBadRequest,
		"key=00:11:22:33:44:55":                        http.StatusNotFound,
		"key=" + cMACA + "&from=10&to=5":               http.StatusBadRequest,
		"key=" + cMACA + "&from=5&to=5":                http.StatusBadRequest,
		"key=" + cMACA + "&from=-5&to=5":               http.StatusBadRequest,
		"key=" + cMACA + "&from=abc":                   http.StatusBadRequest,
		"key=" + cMACA + "&to=abc":                     http.StatusBadRequest,
		fmt.Sprintf("key=%s&from=0&to=%d", cMACA, now): http.StatusBadRequest, // longer than 400 days
	} {
		// DoRaw: some of these requests violate the described parameters on purpose.
		if r := env.DoRaw(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients/history?%s", id, q), nil); r.Status != want {
			t.Errorf("?%s = %d, want %d", q, r.Status, want)
		}
	}
	if r := env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s&from=%d&to=%d",
		id, cMACA, now-400*24*3_600_000, now), nil); r.Status != http.StatusOK {
		t.Errorf("a 400-day range = %d %s", r.Status, r.Body)
	}
}

func TestMaskMACSetting(t *testing.T) {
	env, id := clientsEnv(t)
	const settings = "/api/v1/system/clients"
	if r := env.Do(auth.RoleOperator, http.MethodGet, settings, nil); r.Status != http.StatusForbidden {
		t.Errorf("operator GET settings = %d", r.Status)
	}
	if r := env.Do(auth.RoleOperator, http.MethodPut, settings, map[string]any{"mask_mac": true}); r.Status != http.StatusForbidden {
		t.Errorf("operator PUT settings = %d", r.Status)
	}
	if r := env.Do(hubtest.ReadOnly, http.MethodPut, settings, map[string]any{"mask_mac": true}); r.Status != http.StatusForbidden || r.ErrorCode() != "read_only_token" {
		t.Errorf("read-only PUT = %d %s", r.Status, r.Body)
	}
	if r := env.DoRaw(auth.RoleAdmin, http.MethodPut, settings, map[string]any{}); r.Status != http.StatusBadRequest {
		t.Errorf("PUT without mask_mac = %d", r.Status)
	}
	var s struct {
		MaskMAC        bool  `json:"mask_mac"`
		RetentionHours int64 `json:"retention_hours"`
	}
	r := env.Do(auth.RoleAdmin, http.MethodGet, settings, nil)
	r.JSON(&s)
	if r.Status != http.StatusOK || s.MaskMAC || s.RetentionHours != 720 {
		t.Fatalf("GET settings = %d %+v; masking is off by default", r.Status, s)
	}
	r = env.Do(auth.RoleAdmin, http.MethodPut, settings, map[string]any{"mask_mac": true})
	r.JSON(&s)
	if r.Status != http.StatusOK || !s.MaskMAC || s.RetentionHours != 720 {
		t.Fatalf("PUT settings = %d %+v", r.Status, s)
	}

	r = env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients", id), nil)
	if strings.Contains(string(r.Body), cMACA) || strings.Contains(string(r.Body), cMACB) {
		t.Fatalf("masked list still shows full MACs:\n%s", r.Body)
	}
	var l clientList
	r.JSON(&l)
	a := l.Items[0]
	if !l.MaskMAC || a.MAC != "a4:83:e7:**:**:**" || !strings.HasPrefix(a.Key, "m-") || a.Hostname != "alice-iphone" {
		t.Errorf("masked item = %+v", a)
	}
	hist := func(key string) int {
		return env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s", id, key), nil).Status
	}
	if got := hist(cMACA); got != http.StatusNotFound {
		t.Errorf("history by the raw MAC while masked = %d, want 404", got)
	}
	now := env.Clock.Now().UnixMilli()
	r = env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s&from=%d&to=%d", id, a.Key, now-3_600_000, now+1), nil)
	var h history
	r.JSON(&h)
	if r.Status != http.StatusOK || h.Key != a.Key || len(h.Rx) != 1 || h.Rx[0].Avg != 1e6 || len(h.Tx) != 1 || h.Tx[0].Avg != 1e5 {
		t.Errorf("history by the masked key = %d %+v; want client A's rates", r.Status, h)
	}
	if got := hist(l.Items[1].Key); got != http.StatusOK {
		t.Errorf("history by client B's masked key = %d", got)
	}

	// The masked key is derived from the hub's secret key (preflight B9,
	// C8): it is stable and nothing about it is stored in the database.
	if l2 := listOf(t, env, id); l2.Items[0].Key != a.Key {
		t.Errorf("masked key changed between requests: %q, then %q", a.Key, l2.Items[0].Key)
	}
	if _, ok, err := env.Store.GetSetting(context.Background(), "clients.mask_key"); err != nil || ok {
		t.Errorf("a mask key was stored in the settings table (ok=%v, err=%v)", ok, err)
	}

	env.Do(auth.RoleAdmin, http.MethodPut, settings, map[string]any{"mask_mac": false})
	if r := env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients", id), nil); !strings.Contains(string(r.Body), cMACA) {
		t.Error("turning masking off did not restore the MACs")
	}
	if got := hist(a.Key); got != http.StatusNotFound {
		t.Errorf("history by a masked key after masking was turned off = %d, want 404", got)
	}
}

// Changing the setting writes a named audit entry (preflight B5); looking
// at per-client data writes one per user, device and view every 15 minutes,
// so that the panel's polling does not flood the log. Neither carries a MAC.
func TestClientsAudit(t *testing.T) {
	env, id := clientsEnv(t)
	ctx := context.Background()
	actions := func() []store.AuditEntry {
		t.Helper()
		all, err := env.Store.ListAudit(ctx, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		var out []store.AuditEntry
		for _, e := range all {
			if strings.HasPrefix(e.Action, "clients.") {
				out = append(out, e)
			}
		}
		return out
	}
	env.Do(auth.RoleAdmin, http.MethodPut, "/api/v1/system/clients", map[string]any{"mask_mac": true})
	got := actions()
	if len(got) != 1 || got[0].Action != "clients.settings" || got[0].Target != "system" || got[0].Detail != `{"mask_mac":true}` {
		t.Fatalf("audit after PUT = %+v", got)
	}

	list := fmt.Sprintf("/api/v1/devices/%d/clients", id)
	hist := fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s", id, cMACA)
	for range 3 {
		env.Do(auth.RoleOperator, http.MethodGet, list, nil)
		env.Do(auth.RoleOperator, http.MethodGet, hist, nil) // 404 while masked: not audited
	}
	env.Do(auth.RoleAdmin, http.MethodGet, list, nil)
	got = actions()
	if len(got) != 3 {
		t.Fatalf("audit = %+v; want the settings change and one view per user", got)
	}
	for _, e := range got[:2] {
		if e.Action != "clients.view" || e.Target != fmt.Sprintf("device:%d", id) {
			t.Errorf("view entry = %+v", e)
		}
	}
	env.Clock.Advance(16 * time.Minute)
	env.Do(auth.RoleOperator, http.MethodGet, list, nil)
	if got = actions(); len(got) != 4 || got[0].Action != "clients.view" {
		t.Fatalf("audit after 16 minutes = %+v; want a new view entry", got)
	}

	// The same user through a session, or with the token from another
	// address, is audited apart.
	login := env.DoRaw(hubtest.Anonymous, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "operator", "password": hubtest.Password})
	var cookie *http.Cookie
	for _, c := range (&http.Response{Header: login.Header}).Cookies() {
		if c.Name == auth.SessionCookie {
			cookie = c
		}
	}
	if login.Status != http.StatusOK || cookie == nil {
		t.Fatalf("login = %d %s", login.Status, login.Body)
	}
	for range 2 {
		req := httptest.NewRequest(http.MethodGet, hubtest.Origin+list, nil)
		req.RemoteAddr = hubtest.RemoteAddr
		req.AddCookie(cookie)
		if r := env.DoRequest(req); r.Status != http.StatusOK {
			t.Fatalf("session GET = %d %s", r.Status, r.Body)
		}
		req = httptest.NewRequest(http.MethodGet, hubtest.Origin+list, nil)
		req.RemoteAddr = "198.51.100.7:5555"
		req.Header.Set("Authorization", "Bearer "+env.Token(auth.RoleOperator))
		if r := env.DoRequest(req); r.Status != http.StatusOK {
			t.Fatalf("GET from another address = %d %s", r.Status, r.Body)
		}
	}
	got = actions()
	if len(got) != 6 || got[0].Action != "clients.view" || got[1].Action != "clients.view" || got[0].IP != "198.51.100.7" {
		t.Fatalf("audit after a session view and a view from another address = %+v; want one more entry each", got)
	}

	key := listOf(t, env, id).Items[0].Key
	env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s", id, key), nil)
	env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s", id, key), nil)
	got = actions()
	if len(got) != 7 || got[0].Action != "clients.history" {
		t.Fatalf("audit after two history reads = %+v; want one clients.history entry", got)
	}
	for _, e := range got {
		if strings.Contains(e.Detail, cMACA) || strings.Contains(e.Detail, key) || strings.Contains(e.Target, cMACA) {
			t.Errorf("audit entry names the client: %+v", e)
		}
	}
}

// Every clients route is described in openapi.yaml with the same minimum
// role, and every operation described under these paths is served.
func TestClientsRoutesMatchOpenAPI(t *testing.T) {
	env := hubtest.New(t)
	before := map[string]bool{}
	for _, r := range env.Server.Routes() {
		before[r.Pattern] = true
	}
	registerClients(env)
	doc, err := openapi3.NewLoader().LoadFromFile(hubtest.SpecPath())
	if err != nil {
		t.Fatal(err)
	}
	isClients := func(path string) bool {
		return path == "/api/v1/system/clients" || strings.HasPrefix(path, "/api/v1/devices/{id}/clients")
	}
	served := map[string]bool{}
	for _, r := range env.Server.Routes() {
		if before[r.Pattern] {
			continue
		}
		served[r.Pattern] = true
		method, path, _ := strings.Cut(r.Pattern, " ")
		if !isClients(path) {
			t.Errorf("%s is not a clients route", r.Pattern)
		}
		item := doc.Paths.Value(path)
		if item == nil || item.GetOperation(method) == nil {
			t.Errorf("%s is not described in proto/openapi.yaml", r.Pattern)
			continue
		}
		op := item.GetOperation(method)
		public := op.Security != nil && len(*op.Security) == 0
		role, _ := op.Extensions["x-min-role"].(string)
		if r.Public || public || role != string(r.Min) {
			t.Errorf("%s: code says public=%v min=%q, openapi.yaml says public=%v x-min-role=%q", r.Pattern, r.Public, r.Min, public, role)
		}
		if r.Min == auth.RoleViewer {
			t.Errorf("%s is open to viewers", r.Pattern)
		}
	}
	if len(served) != 4 {
		t.Errorf("%d clients routes registered; want 4", len(served))
	}
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			if p := method + " " + path; isClients(path) && !served[p] {
				t.Errorf("openapi.yaml describes %s, which no handler serves", p)
			}
		}
	}
}
