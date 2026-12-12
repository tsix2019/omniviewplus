package promexport

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/promtext"
)

const nastyName = "web \"01\"\\edge\nx"

type seeded struct {
	e      *hubtest.Env
	exp    *Exporter
	d1, d2 int64
	now    int64
}

func seed(t *testing.T) *seeded {
	t.Helper()
	ctx := context.Background()
	e := hubtest.New(t)
	now := e.Clock.Now().UnixMilli()
	d1, err := e.Store.CreateDevice(ctx, nastyName, "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	d2, err := e.Store.CreateDevice(ctx, "nas", "", "hash-2", "")
	if err != nil {
		t.Fatal(err)
	}
	e.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: d1, Metric: "cpu.usage", TS: now, Value: 42.5},
		{DeviceID: d2, Metric: "cpu.usage", TS: now - 1000, Value: 7},
		{DeviceID: d1, Metric: "disk.usage", Label: "/", TS: now, Value: 80},
		{DeviceID: d1, Metric: "disk.usage", Label: "/mnt/a \"b\"", TS: now, Value: 55},
		{DeviceID: d1, Metric: "net.rx_total", Label: "eth0", TS: now, Value: 123456789},
		{DeviceID: d1, Metric: "mem.total", TS: now, Value: 16e9},
		{DeviceID: d2, Metric: "uptime", TS: now - 25*3600*1000, Value: 5}, // older than MaxAge
		{DeviceID: d1, Metric: "device.up", TS: now, Value: 9},             // collides with a fixed metric
		{DeviceID: d1, Metric: "a.b_c", TS: now, Value: 1},                 // these two collide after renaming
		{DeviceID: d1, Metric: "a_b.c", TS: now, Value: 2},
	})
	if err := e.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	err = e.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO probes(id, device_id, name, kind, target, enabled, last_ok, last_checked_at, created_at) VALUES
				(1, ?, 'site', 'http', 'https://example.com', 1, 1, ?, 1),
				(2, ?, 'db', 'tcp', '10.0.0.5:5432', 1, 0, ?, 1),
				(3, ?, 'never-run', 'tcp', '10.0.0.6:22', 1, NULL, 0, 1),
				(4, ?, 'switched-off', 'tcp', '10.0.0.7:22', 0, 1, ?, 1)`, []any{d1, now, d1, now, d2, d2, now}},
			{`INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES (1, ?, 1, 30, ''), (1, ?, 1, 12, ''), (2, ?, 0, 0, 'refused'), (4, ?, 1, 5, '')`, []any{now - 60000, now, now, now}},
			{`INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at) VALUES (?, 'k1', 'metric', 'warning', 't', 'd', ?), (?, 'k2', 'offline', 'critical', 't', 'd', ?)`, []any{d1, now, d2, now}},
		} {
			if _, err := tx.Exec(q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	exp := New(Options{Store: e.Store, Clock: e.Clock, Online: func(id int64) bool { return id == d1 }})
	exp.RegisterRoutes(e.Server)
	return &seeded{e: e, exp: exp, d1: d1, d2: d2, now: now}
}

func family(t *testing.T, fams []promtext.Family, name string) promtext.Family {
	t.Helper()
	for _, f := range fams {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("family %s missing", name)
	return promtext.Family{}
}

func hasFamily(fams []promtext.Family, name string) bool {
	for _, f := range fams {
		if f.Name == name {
			return true
		}
	}
	return false
}

// sample returns the sample whose labels include every pair in want.
func sample(t *testing.T, f promtext.Family, want map[string]string) promtext.Sample {
	t.Helper()
next:
	for _, s := range f.Samples {
		for k, v := range want {
			if got, ok := s.Labels[k]; !ok || got != v {
				continue next
			}
		}
		return s
	}
	t.Fatalf("%s has no sample with labels %v; samples: %+v", f.Name, want, f.Samples)
	return promtext.Sample{}
}

func TestExport_Shape(t *testing.T) {
	s := seed(t)
	var buf bytes.Buffer
	if err := s.exp.Export(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	fams, err := promtext.Parse(strings.NewReader(out))
	if err != nil {
		t.Fatalf("output is not valid exposition text: %v\n%s", err, out)
	}
	id1, id2 := strconv.FormatInt(s.d1, 10), strconv.FormatInt(s.d2, 10)

	// Every family has HELP and TYPE, and every series sample has exactly the three labels.
	fixed := map[string]bool{"ovp_device_up": true, "ovp_probe_up": true, "ovp_probe_latency_ms": true, "ovp_alerts_firing": true}
	for _, f := range fams {
		if f.Help == "" || !strings.Contains(out, "# TYPE "+f.Name+" ") {
			t.Errorf("%s lacks HELP or TYPE", f.Name)
		}
		if !strings.HasPrefix(f.Name, "ovp_") {
			t.Errorf("unexpected family %s", f.Name)
		}
		if fixed[f.Name] {
			continue
		}
		for _, sm := range f.Samples {
			if len(sm.Labels) != 3 || sm.TS == 0 {
				t.Errorf("%s sample %+v: want labels device, device_id, label and a timestamp", f.Name, sm)
			}
			if _, ok := sm.Labels["label"]; !ok {
				t.Errorf("%s sample without label: %+v", f.Name, sm)
			}
		}
	}

	cpu := family(t, fams, "ovp_cpu_usage")
	if cpu.Type != "gauge" || len(cpu.Samples) != 2 {
		t.Fatalf("cpu family = %+v", cpu)
	}
	c1 := sample(t, cpu, map[string]string{"device_id": id1})
	if c1.Labels["device"] != nastyName || c1.Labels["label"] != "" || c1.Value != 42.5 || c1.TS != s.now {
		t.Fatalf("cpu sample of device 1 = %+v", c1)
	}
	if c2 := sample(t, cpu, map[string]string{"device_id": id2}); c2.Labels["device"] != "nas" || c2.Value != 7 || c2.TS != s.now-1000 {
		t.Fatalf("cpu sample of device 2 = %+v", c2)
	}

	disk := family(t, fams, "ovp_disk_usage")
	if len(disk.Samples) != 2 || sample(t, disk, map[string]string{"label": "/mnt/a \"b\""}).Value != 55 {
		t.Fatalf("disk family = %+v", disk)
	}
	if f := family(t, fams, "ovp_net_rx_total"); f.Type != "counter" || sample(t, f, map[string]string{"label": "eth0"}).Value != 123456789 {
		t.Fatalf("net family = %+v", f)
	}
	if f := family(t, fams, "ovp_mem_total"); f.Type != "untyped" {
		t.Fatalf("mem.total type = %s, want untyped", f.Type)
	}
	if hasFamily(fams, "ovp_uptime") {
		t.Error("a series older than MaxAge was exported")
	}
	if f := family(t, fams, "ovp_a_b_c"); len(f.Samples) != 1 {
		t.Fatalf("colliding names: %+v", f)
	}

	up := family(t, fams, "ovp_device_up")
	if up.Type != "gauge" || len(up.Samples) != 2 ||
		sample(t, up, map[string]string{"device_id": id1}).Value != 1 ||
		sample(t, up, map[string]string{"device_id": id2, "device": "nas"}).Value != 0 {
		t.Fatalf("device_up = %+v", up)
	}
	for _, sm := range up.Samples {
		if sm.TS != 0 || sm.Value == 9 {
			t.Fatalf("device_up sample = %+v (the device.up series must not leak in)", sm)
		}
	}

	pu := family(t, fams, "ovp_probe_up")
	if len(pu.Samples) != 2 {
		t.Fatalf("probe_up = %+v, want only the two enabled probes that have run", pu)
	}
	p1 := sample(t, pu, map[string]string{"probe_id": "1"})
	if p1.Value != 1 || p1.Labels["probe"] != "site" || p1.Labels["kind"] != "http" || p1.Labels["device_id"] != id1 || p1.Labels["device"] != nastyName {
		t.Fatalf("probe 1 = %+v", p1)
	}
	if sample(t, pu, map[string]string{"probe_id": "2"}).Value != 0 {
		t.Fatal("probe 2 should be down")
	}
	pl := family(t, fams, "ovp_probe_latency_ms")
	if len(pl.Samples) != 2 || sample(t, pl, map[string]string{"probe_id": "1"}).Value != 12 {
		t.Fatalf("probe_latency = %+v", pl)
	}

	al := family(t, fams, "ovp_alerts_firing")
	if len(al.Samples) != 3 ||
		sample(t, al, map[string]string{"severity": "info"}).Value != 0 ||
		sample(t, al, map[string]string{"severity": "warning"}).Value != 1 ||
		sample(t, al, map[string]string{"severity": "critical"}).Value != 1 {
		t.Fatalf("alerts_firing = %+v", al)
	}
}

func TestExport_EmptyHub(t *testing.T) {
	e := hubtest.New(t)
	exp := New(Options{Store: e.Store, Clock: e.Clock, Online: e.Ingest.Online})
	var buf bytes.Buffer
	if err := exp.Export(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	fams, err := promtext.Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	// With no devices only the alert counters have samples.
	if al := family(t, fams, "ovp_alerts_firing"); len(al.Samples) != 3 {
		t.Fatalf("alerts_firing = %+v", al)
	}
}

func TestMetricsRoute_AuthAndContract(t *testing.T) {
	s := seed(t)

	if resp := s.e.Do(hubtest.Anonymous, http.MethodGet, "/metrics", nil); resp.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous /metrics = %d, want 401", resp.Status)
	}
	// Any role's token will do.
	if resp := s.e.Do(auth.RoleViewer, http.MethodGet, "/metrics", nil); resp.Status != http.StatusOK {
		t.Fatalf("/metrics with a viewer token = %d: %s", resp.Status, resp.Body)
	}

	// A read-scope token is enough. Do checks status and media type against openapi.yaml.
	resp := s.e.Do(hubtest.ReadOnly, http.MethodGet, "/metrics", nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("/metrics with read token = %d: %s", resp.Status, resp.Body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != promtext.ContentType {
		t.Fatalf("Content-Type = %q", ct)
	}
	fams, err := promtext.Parse(bytes.NewReader(resp.Body))
	if err != nil || !hasFamily(fams, "ovp_cpu_usage") {
		t.Fatalf("body does not parse or lacks ovp_cpu_usage: %v", err)
	}
}

// A cookie session is refused with 403 token_required, even for an admin:
// scrapers use API tokens only.
func TestMetricsRoute_SessionGetsTokenRequired(t *testing.T) {
	s := seed(t)
	login := httptest.NewRequest(http.MethodGet, hubtest.Origin+"/api/v1/me", nil)
	rec := httptest.NewRecorder()
	if err := s.e.Server.StartSession(rec, login, s.e.UserID(auth.RoleAdmin)); err != nil {
		t.Fatal(err)
	}
	var session *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie {
			session = c
		}
	}
	if session == nil {
		t.Fatal("no session cookie")
	}
	req := httptest.NewRequest(http.MethodGet, hubtest.Origin+"/metrics", nil)
	req.AddCookie(session)
	rec = httptest.NewRecorder()
	s.e.Handler.ServeHTTP(rec, req)
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	if rec.Code != http.StatusForbidden || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Error.Code != "token_required" {
		t.Fatalf("/metrics with a session = %d %s, want 403 token_required", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "ovp_cpu_usage") {
		t.Fatal("the refusal leaks metrics")
	}
}

// D3: a read-scope token of a viewer keeps the viewer role for GETs, which
// is enough to scrape.
func TestMetricsRoute_ViewerReadToken(t *testing.T) {
	s := seed(t)
	plain, hash := ingest.NewToken(ingest.PrefixAPI)
	if _, err := s.e.Store.CreateAPIToken(context.Background(), s.e.UserID(auth.RoleViewer), "prom", hash, "read", nil, s.now); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, hubtest.Origin+"/metrics", nil)
	req.Header.Set("Authorization", "Bearer "+plain)
	rec := httptest.NewRecorder()
	s.e.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/metrics with a viewer's read token = %d %s", rec.Code, rec.Body)
	}
	if fams, err := promtext.Parse(rec.Body); err != nil || !hasFamily(fams, "ovp_device_up") {
		t.Fatalf("body does not parse or lacks ovp_device_up: %v", err)
	}
}

// Probes run by the hub have no device: their device and device_id labels
// are empty, never "0" and never the name of some device.
func TestExport_HubProbe(t *testing.T) {
	s := seed(t)
	err := s.e.Store.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO probes(id, device_id, name, kind, target, enabled, last_ok, last_checked_at, created_at, runner)
			VALUES (9, NULL, 'edge', 'icmp', '192.0.2.10', 1, 0, ?, 1, 'hub')`, s.now); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES (9, ?, 0, 250, 'timeout')`, s.now)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := s.exp.Export(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	fams, err := promtext.Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ovp_probe_up", "ovp_probe_latency_ms"} {
		f := family(t, fams, name)
		sm := sample(t, f, map[string]string{"probe_id": "9"})
		if sm.Labels["device"] != "" || sm.Labels["device_id"] != "" || sm.Labels["probe"] != "edge" || sm.Labels["kind"] != "icmp" || len(sm.Labels) != 5 {
			t.Fatalf("%s of the hub probe = %+v", name, sm)
		}
	}
	if v := sample(t, family(t, fams, "ovp_probe_up"), map[string]string{"probe_id": "9"}).Value; v != 0 {
		t.Fatalf("hub probe up = %v, want 0", v)
	}
	if v := sample(t, family(t, fams, "ovp_probe_latency_ms"), map[string]string{"probe_id": "9"}).Value; v != 250 {
		t.Fatalf("hub probe latency = %v, want 250", v)
	}
}

// The exposition carries names, kinds and label strings only: no probe
// targets or details, no device addresses, hostnames or token hashes.
func TestExport_NoSecretsOrTargets(t *testing.T) {
	s := seed(t)
	err := s.e.Store.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE devices SET hostname = 'secret-host.lan', last_ip = '198.51.100.7', fingerprint = 'fp-secret', note = 'note-secret'`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	resp := s.e.Do(hubtest.ReadOnly, http.MethodGet, "/metrics", nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("/metrics = %d", resp.Status)
	}
	body := string(resp.Body)
	for _, leak := range []string{
		"example.com", "10.0.0.5", "10.0.0.6", "10.0.0.7", "refused",
		"secret-host", "198.51.100.7", "fp-secret", "note-secret", "hash-1", "hash-2",
		s.e.Token(hubtest.ReadOnly),
	} {
		if strings.Contains(body, leak) {
			t.Errorf("/metrics output contains %q", leak)
		}
	}
}

// A hostile device name cannot add lines, labels or families: it stays one
// escaped label value.
func TestExport_DeviceNameInjection(t *testing.T) {
	e := hubtest.New(t)
	ctx := context.Background()
	evil := "x\"} 1\novp_device_up{device=\"pwn\",device_id=\"999\"} 1\n# TYPE ovp_evil gauge\n\\"
	id, err := e.Store.CreateDevice(ctx, evil, "", "hash-e", "")
	if err != nil {
		t.Fatal(err)
	}
	e.Store.AppendSamples([]store.SamplePoint{{DeviceID: id, Metric: "cpu.usage", Label: "a\"}\n", TS: e.Clock.Now().UnixMilli(), Value: 1}})
	if err := e.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := New(Options{Store: e.Store, Clock: e.Clock, Online: e.Ingest.Online}).Export(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	fams, err := promtext.Parse(&buf)
	if err != nil {
		t.Fatalf("output does not parse: %v", err)
	}
	if hasFamily(fams, "ovp_evil") {
		t.Fatal("a device name injected a family")
	}
	up := family(t, fams, "ovp_device_up")
	if len(up.Samples) != 1 || up.Samples[0].Labels["device"] != evil || up.Samples[0].Labels["device_id"] != strconv.FormatInt(id, 10) {
		t.Fatalf("device_up = %+v", up)
	}
	if c := family(t, fams, "ovp_cpu_usage"); len(c.Samples) != 1 || c.Samples[0].Labels["label"] != "a\"}\n" || c.Samples[0].Labels["device"] != evil {
		t.Fatalf("cpu = %+v", c)
	}
}

// A look-alike internal name cannot change a family's TYPE or HELP, and
// cannot remove other devices' rows: TYPE depends on the exported name only,
// HELP comes from the registry name, and every row of the family is kept.
// net.rx.total even sorts before net.rx_total ('.' < '_').
func TestExport_LookAlikeNameDoesNotSetType(t *testing.T) {
	for _, lookAlike := range []string{"net_rx.total", "net.rx.total"} {
		t.Run(lookAlike, func(t *testing.T) {
			e := hubtest.New(t)
			ctx := context.Background()
			low, err := e.Store.CreateDevice(ctx, "low", "", "hash-l", "")
			if err != nil {
				t.Fatal(err)
			}
			high, err := e.Store.CreateDevice(ctx, "high", "", "hash-h", "")
			if err != nil {
				t.Fatal(err)
			}
			now := e.Clock.Now().UnixMilli()
			e.Store.AppendSamples([]store.SamplePoint{
				{DeviceID: low, Metric: lookAlike, Label: "eth0", TS: now, Value: 1},       // look-alike, lower device id
				{DeviceID: high, Metric: "net.rx_total", Label: "eth0", TS: now, Value: 2}, // the real counter
			})
			if err := e.Store.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			if err := New(Options{Store: e.Store, Clock: e.Clock, Online: e.Ingest.Online}).Export(ctx, &buf); err != nil {
				t.Fatal(err)
			}
			fams, err := promtext.Parse(&buf)
			if err != nil {
				t.Fatal(err)
			}
			f := family(t, fams, "ovp_net_rx_total")
			if f.Type != "counter" || f.Help != "OmniViewPlus metric net.rx_total" {
				t.Fatalf("family = %s %q, want counter with the help of net.rx_total", f.Type, f.Help)
			}
			if len(f.Samples) != 2 {
				t.Fatalf("samples = %+v, want one per device", f.Samples)
			}
			if v := sample(t, f, map[string]string{"device_id": strconv.FormatInt(high, 10)}).Value; v != 2 {
				t.Fatalf("real counter of device %d = %v, want 2", high, v)
			}
			if v := sample(t, f, map[string]string{"device_id": strconv.FormatInt(low, 10)}).Value; v != 1 {
				t.Fatalf("look-alike of device %d = %v, want 1 (it affects only its own rows)", low, v)
			}
		})
	}
}

// A family without a registry name takes its HELP from its smallest
// internal name; its TYPE follows the exported name.
func TestExport_HelpOfUnregisteredFamily(t *testing.T) {
	s := seed(t)
	var buf bytes.Buffer
	if err := s.exp.Export(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	fams, err := promtext.Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if f := family(t, fams, "ovp_a_b_c"); f.Help != "OmniViewPlus metric a.b_c" || f.Type != "gauge" {
		t.Fatalf("ovp_a_b_c = %s %q", f.Type, f.Help)
	}
	if f := family(t, fams, "ovp_mem_total"); f.Help != "OmniViewPlus metric mem.total" || f.Type != "untyped" {
		t.Fatalf("ovp_mem_total = %s %q", f.Type, f.Help)
	}
}

// Registry names map to distinct exported names, so the HELP lookup by
// exported name is well defined.
func TestRegistryNamesAreDistinct(t *testing.T) {
	seen := map[string]string{}
	for _, m := range registryNames() {
		n := promtext.MetricName(m)
		if prev, ok := seen[n]; ok {
			t.Fatalf("%s and %s both export as %s", prev, m, n)
		}
		seen[n] = m
	}
	for _, m := range []string{"net.rx_total", "net.tx_total", "cpu.usage", "smart.power_on_hours", "traffic.days_left", "pkg.updates"} {
		if seen[promtext.MetricName(m)] != m {
			t.Errorf("%s is missing from the registry", m)
		}
	}
}

// Concurrent scrapes share one build: one set of store reads, one body.
// A scrape after the build has finished reads again (no stale cache).
func TestExport_ConcurrentScrapesShareOneRead(t *testing.T) {
	s := seed(t)
	var reads atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	load := s.exp.load
	s.exp.load = func(ctx context.Context, sinceMS int64) (*store.PromData, error) {
		if reads.Add(1) == 1 {
			close(started)
			<-release
		}
		return load(ctx, sinceMS)
	}
	const n = 8
	joined := make(chan struct{}, n)
	s.exp.onJoin = func() { joined <- struct{}{} }

	wait := func(ch <-chan struct{}, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(10 * time.Second):
			t.Fatalf("timed out waiting for %s", what)
		}
	}
	outs := make([]bytes.Buffer, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	scrape := func(i int) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = s.exp.Export(context.Background(), &outs[i])
		}()
	}
	scrape(0)
	wait(started, "the first build")
	for i := 1; i < n; i++ {
		scrape(i)
	}
	for i := 1; i < n; i++ {
		wait(joined, "a scrape to join the build")
	}
	close(release)
	wg.Wait()

	if got := reads.Load(); got != 1 {
		t.Fatalf("%d concurrent scrapes made %d store reads, want 1", n, got)
	}
	for i := range outs {
		if errs[i] != nil {
			t.Fatalf("scrape %d: %v", i, errs[i])
		}
		if outs[i].String() != outs[0].String() {
			t.Fatalf("scrape %d got a different body", i)
		}
	}
	if fams, err := promtext.Parse(&outs[0]); err != nil || !hasFamily(fams, "ovp_cpu_usage") {
		t.Fatalf("shared body does not parse or lacks ovp_cpu_usage: %v", err)
	}

	var again bytes.Buffer
	if err := s.exp.Export(context.Background(), &again); err != nil {
		t.Fatal(err)
	}
	if got := reads.Load(); got != 2 {
		t.Fatalf("a later scrape made %d reads in total, want 2", got)
	}
}

// A scrape waiting for another scrape's build gives up when its own request
// is cancelled; the build itself is not cancelled by any one request.
func TestExport_WaiterHonoursItsContext(t *testing.T) {
	s := seed(t)
	started, release := make(chan struct{}), make(chan struct{})
	load := s.exp.load
	var once sync.Once
	s.exp.load = func(ctx context.Context, sinceMS int64) (*store.PromData, error) {
		once.Do(func() { close(started); <-release })
		return load(ctx, sinceMS)
	}
	joined := make(chan struct{}, 1)
	s.exp.onJoin = func() { joined <- struct{}{} }

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	leaderErr := make(chan error, 1)
	var leaderOut bytes.Buffer
	go func() { leaderErr <- s.exp.Export(leaderCtx, &leaderOut) }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the build")
	}
	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	waiterErr := make(chan error, 1)
	go func() { waiterErr <- s.exp.Export(waiterCtx, io.Discard) }()
	select {
	case <-joined:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the second scrape to join")
	}
	cancelWaiter()
	select {
	case err := <-waiterErr:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled waiter = %v, want context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a cancelled waiter kept waiting")
	}
	cancelLeader() // must not abort the shared build
	close(release)
	select {
	case err := <-leaderErr:
		if err != nil {
			t.Fatalf("leader = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the leader")
	}
	if _, err := promtext.Parse(&leaderOut); err != nil {
		t.Fatal(err)
	}
}

// The shared build is detached from the requests but bounded: a build that
// does not finish within buildTimeout fails with DeadlineExceeded.
func TestExport_BuildIsBounded(t *testing.T) {
	s := seed(t)
	old := buildTimeout
	buildTimeout = 20 * time.Millisecond
	t.Cleanup(func() { buildTimeout = old })
	s.exp.load = func(ctx context.Context, sinceMS int64) (*store.PromData, error) {
		<-ctx.Done() // a store read that never finishes on its own
		return nil, ctx.Err()
	}
	done := make(chan error, 1)
	go func() { done <- s.exp.Export(context.Background(), io.Discard) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Export = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the build was not bounded")
	}
}

// If the build panics, the panic reaches the scrape that started it, a
// scrape that joined it gets errBuildPanicked instead of hanging, and the
// next scrape builds again.
func TestExport_BuildPanic(t *testing.T) {
	s := seed(t)
	var reads atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	load := s.exp.load
	s.exp.load = func(ctx context.Context, sinceMS int64) (*store.PromData, error) {
		if reads.Add(1) == 1 {
			close(started)
			<-release
			panic("boom")
		}
		return load(ctx, sinceMS)
	}
	joined := make(chan struct{}, 1)
	s.exp.onJoin = func() { joined <- struct{}{} }
	wait := func(ch <-chan struct{}, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(10 * time.Second):
			t.Fatalf("timed out waiting for %s", what)
		}
	}

	recovered := make(chan any, 1)
	go func() {
		defer func() { recovered <- recover() }()
		_ = s.exp.Export(context.Background(), io.Discard)
	}()
	wait(started, "the build")
	waiterErr := make(chan error, 1)
	go func() { waiterErr <- s.exp.Export(context.Background(), io.Discard) }()
	wait(joined, "the second scrape to join")
	close(release)

	select {
	case v := <-recovered:
		if v != "boom" {
			t.Fatalf("leader recovered %v, want the panic", v)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the leader")
	}
	select {
	case err := <-waiterErr:
		if !errors.Is(err, errBuildPanicked) {
			t.Fatalf("waiter = %v, want errBuildPanicked", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the waiter hangs after the build panicked")
	}

	var buf bytes.Buffer
	if err := s.exp.Export(context.Background(), &buf); err != nil {
		t.Fatalf("next scrape = %v", err)
	}
	if reads.Load() != 2 {
		t.Fatalf("reads = %d, want 2: the next scrape must build again", reads.Load())
	}
	if fams, err := promtext.Parse(&buf); err != nil || !hasFamily(fams, "ovp_cpu_usage") {
		t.Fatalf("next scrape body: %v", err)
	}
}
