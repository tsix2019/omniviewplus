package mobile

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/store"
)

type fakeOnline map[int64]bool

func (f fakeOnline) Online(id int64) bool { return f[id] }

type summary struct {
	At      int64  `json:"at"`
	HubName string `json:"hub_name"`
	Counts  struct {
		Online     int `json:"online"`
		Offline    int `json:"offline"`
		Firing     int `json:"firing"`
		ProbesDown int `json:"probes_down"`
	} `json:"counts"`
	Devices []struct {
		ID      int64    `json:"id"`
		Name    string   `json:"name"`
		Online  bool     `json:"online"`
		Status  string   `json:"status"`
		CPU     *float64 `json:"cpu"`
		Mem     *float64 `json:"mem"`
		DiskMax *float64 `json:"disk_max"`
	} `json:"devices"`
	TopAlert *struct {
		ID       int64  `json:"id"`
		Severity string `json:"severity"`
		Title    string `json:"title"`
		FiredAt  int64  `json:"fired_at"`
	} `json:"top_alert"`
}

type summaryFixture struct {
	*testEnv
	phone          session
	nas, pi, spare int64
}

func (e *testEnv) exec(query string, args ...any) {
	e.t.Helper()
	err := e.Store.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
	if err != nil {
		e.t.Fatalf("%s: %v", query, err)
	}
}

// fireAlert inserts a firing alert; dev nil stores NULL (an alert of a hub-run probe).
func (e *testEnv) fireAlert(dev any, key, severity, title string, firedAt int64) {
	e.exec(`INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at) VALUES(?,?,?,?,?,?,?)`,
		dev, key, "metric", severity, title, "", firedAt)
}

// failingProbe inserts an enabled probe whose last check failed; dev nil
// stores a probe the hub runs itself (runner=hub, no device).
func (e *testEnv) failingProbe(dev any, name string) {
	runner := "agent"
	if dev == nil {
		runner = "hub"
	}
	e.exec(`INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, created_at, runner) VALUES(?,?,?,?,?,?,?,?)`,
		dev, name, "tcp", "127.0.0.1:1", 1, 0, 1, runner)
}

// newSummaryFixture has three devices: nas (online, with metrics), pi
// (connected before, offline now, with a stale sample) and spare (never
// connected). Two alerts of nas fire, plus one of a hub-run probe; one
// probe of nas fails, plus one the hub runs.
func newSummaryFixture(t *testing.T) *summaryFixture {
	t.Helper()
	online := fakeOnline{}
	e := newTestEnv(t, withOnline(online), withConfig(func(c *config.Config) { c.PublicURL = "https://home.example.com" }))
	ctx := context.Background()
	nas, err := e.Store.CreateDevice(ctx, "nas", "", "hash-nas", "")
	if err != nil {
		t.Fatal(err)
	}
	pi, err := e.Store.CreateDevice(ctx, "pi", "", "hash-pi", "")
	if err != nil {
		t.Fatal(err)
	}
	spare, err := e.Store.CreateDevice(ctx, "spare", "", "hash-spare", "")
	if err != nil {
		t.Fatal(err)
	}
	online[nas] = true
	now := e.Clock.Now().UnixMilli()
	e.exec(`UPDATE devices SET last_seen = ? WHERE id IN (?, ?)`, now-60_000, nas, pi)
	e.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: nas, Metric: "cpu.usage", TS: now, Value: 12.54},
		{DeviceID: nas, Metric: "mem.usage", TS: now, Value: 48.1},
		{DeviceID: nas, Metric: "disk.usage", Label: "/", TS: now, Value: 40},
		{DeviceID: nas, Metric: "disk.usage", Label: "/data", TS: now, Value: 71.04},
		{DeviceID: pi, Metric: "cpu.usage", TS: now, Value: 99},
	})
	if err := e.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	e.fireAlert(nas, "k1", "warning", "warm", now-5000)
	e.fireAlert(nas, "k2", "critical", "nas offline", now-1000)
	e.fireAlert(nil, "k0", "info", "hub probe failed", now-9000)
	e.failingProbe(nas, "web")
	e.failingProbe(nil, "router")
	return &summaryFixture{testEnv: e, phone: e.pair("viewer", "iPhone", "ios"), nas: nas, pi: pi, spare: spare}
}

func (f *summaryFixture) get(token, query string) (summary, *resp) {
	f.t.Helper()
	r := f.bearer(token, "GET", "/api/v1/mobile/summary"+query, nil).mustStatus(http.StatusOK)
	var s summary
	r.JSON(&s)
	return s, r
}

func TestSummaryContent(t *testing.T) {
	f := newSummaryFixture(t)
	s, r := f.get(f.phone.WidgetToken, "?devices="+itoa(f.nas)+","+itoa(f.pi))
	if r.Header.Get("Cache-Control") != "private, max-age=10" {
		t.Fatalf("Cache-Control = %q", r.Header.Get("Cache-Control"))
	}
	if s.At != f.Clock.Now().UnixMilli() || s.HubName != "home.example.com" {
		t.Fatalf("at %d, hub_name %q", s.At, s.HubName)
	}
	// As in the overview: the never-connected spare is neither online nor
	// offline; the hub-run probe and its alert count.
	if c := s.Counts; c.Online != 1 || c.Offline != 1 || c.Firing != 3 || c.ProbesDown != 2 {
		t.Fatalf("counts = %+v", c)
	}
	if len(s.Devices) != 2 {
		t.Fatalf("devices = %+v", s.Devices)
	}
	nas, pi := s.Devices[0], s.Devices[1]
	if nas.ID != f.nas || nas.Name != "nas" || !nas.Online || nas.CPU == nil || *nas.CPU != 12.5 ||
		nas.Mem == nil || *nas.Mem != 48.1 || nas.DiskMax == nil || *nas.DiskMax != 71 {
		t.Fatalf("nas = %+v", nas)
	}
	if pi.ID != f.pi || pi.Online || pi.CPU != nil || pi.Mem != nil || pi.DiskMax != nil {
		t.Fatalf("offline pi = %+v; want nulls", pi)
	}
	if s.TopAlert == nil || s.TopAlert.Title != "nas offline" || s.TopAlert.Severity != "critical" {
		t.Fatalf("top_alert = %+v", s.TopAlert)
	}

	if nas.Status != "online" || pi.Status != "offline" {
		t.Fatalf("status: nas %q, pi %q", nas.Status, pi.Status)
	}

	// The phone token works too; without ?devices= the list is empty, not null.
	s, r = f.get(f.phone.Token, "")
	if len(s.Devices) != 0 || !strings.Contains(string(r.Body), `"devices":[]`) {
		t.Fatalf("without ?devices=: %s", r.Body)
	}
}

// Each device carries the overview's three-way status (api.DeviceStatus):
// a device that never connected is "never", not "offline"; online stays a
// boolean for older apps.
func TestSummaryDeviceStatus(t *testing.T) {
	f := newSummaryFixture(t)
	s, r := f.get(f.phone.WidgetToken, "?devices="+itoa(f.spare)+","+itoa(f.pi)+","+itoa(f.nas))
	want := []struct {
		id     int64
		status string
		online bool
	}{{f.spare, "never", false}, {f.pi, "offline", false}, {f.nas, "online", true}}
	if len(s.Devices) != len(want) {
		t.Fatalf("devices = %s", r.Body)
	}
	for i, w := range want {
		d := s.Devices[i]
		if d.ID != w.id || d.Status != w.status || d.Online != w.online {
			t.Errorf("device %d = %+v; want status %q, online %v", i, d, w.status, w.online)
		}
	}
	if spare := s.Devices[0]; spare.CPU != nil || spare.Mem != nil || spare.DiskMax != nil {
		t.Errorf("never-connected spare = %+v; want null metrics", spare)
	}
}

// The summary's counts follow the overview's rules (one implementation):
// same online, offline, firing and failing numbers for the same data.
func TestSummaryCountsMatchOverview(t *testing.T) {
	e := newTestEnv(t) // the hub's real connection registry, as the overview uses
	ctx := context.Background()
	seen, err := e.Store.CreateDevice(ctx, "seen", "", "hash-seen", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.CreateDevice(ctx, "never", "", "hash-never", ""); err != nil {
		t.Fatal(err)
	}
	now := e.Clock.Now().UnixMilli()
	e.exec(`UPDATE devices SET last_seen = ? WHERE id = ?`, now-60_000, seen)
	e.fireAlert(seen, "a", "warning", "a", now)
	e.fireAlert(nil, "b", "critical", "b", now)
	e.failingProbe(seen, "p1")
	e.failingProbe(nil, "p2")
	phone := e.pair("viewer", "p", "android")

	var sum summary
	e.bearer(phone.WidgetToken, "GET", "/api/v1/mobile/summary", nil).mustStatus(http.StatusOK).JSON(&sum)
	var ov struct {
		Summary struct {
			Online, Offline, NeverConnected int
			FiringAlerts                    int `json:"firing_alerts"`
			FailingProbes                   int `json:"failing_probes"`
		} `json:"summary"`
	}
	e.bearer(phone.Token, "GET", "/api/v1/overview", nil).mustStatus(http.StatusOK).JSON(&ov)
	o, c := ov.Summary, sum.Counts
	if c.Online != o.Online || c.Offline != o.Offline || c.Firing != o.FiringAlerts || c.ProbesDown != o.FailingProbes {
		t.Fatalf("summary counts %+v differ from the overview %+v", c, o)
	}
	if c.Online != 0 || c.Offline != 1 || c.Firing != 2 || c.ProbesDown != 2 {
		t.Fatalf("counts = %+v", c)
	}
}

func TestSummaryWithoutAlerts(t *testing.T) {
	e := newTestEnv(t)
	phone := e.pair("viewer", "p", "android")
	r := e.bearer(phone.WidgetToken, "GET", "/api/v1/mobile/summary", nil).mustStatus(http.StatusOK)
	if !strings.Contains(string(r.Body), `"top_alert":null`) {
		t.Fatalf("body = %s", r.Body)
	}
}

func TestSummaryIsCachedForTenSeconds(t *testing.T) {
	f := newSummaryFixture(t)
	first, _ := f.get(f.phone.WidgetToken, "")
	f.fireAlert(f.nas, "k3", "critical", "newer", f.Clock.Now().UnixMilli())
	f.Clock.Advance(9 * time.Second)
	cached, _ := f.get(f.phone.WidgetToken, "")
	if cached.At != first.At || cached.Counts.Firing != 3 {
		t.Fatalf("within 10 s: %+v; want the cached %+v", cached, first)
	}
	withDevice, _ := f.get(f.phone.WidgetToken, "?devices="+itoa(f.nas))
	if withDevice.Counts.Firing != 4 {
		t.Fatalf("another device list shares the cache entry: %+v", withDevice.Counts)
	}
	f.Clock.Advance(time.Second)
	fresh, _ := f.get(f.phone.WidgetToken, "")
	if fresh.At == first.At || fresh.Counts.Firing != 4 || fresh.TopAlert.Title != "newer" {
		t.Fatalf("after 10 s: %+v", fresh)
	}
}

func TestSummaryAcceptsOnlyPhoneTokens(t *testing.T) {
	f := newSummaryFixture(t)
	path := "/api/v1/mobile/summary"
	if r := f.anon("GET", path, nil); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("anonymous: %d %q", r.Status, r.ErrorCode())
	}
	if r := f.Do(auth.RoleAdmin, "GET", path, nil); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("API token: %d %q", r.Status, r.ErrorCode())
	}
	if r := f.withCookie(f.login("viewer"), "GET", path, nil); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("cookie session: %d %q", r.Status, r.ErrorCode())
	}
	if r := f.bearer(auth.WidgetTokenPrefix+strings.Repeat("x", 43), "GET", path, nil); r.Status != 401 {
		t.Fatalf("made-up widget token: %d", r.Status)
	}
	// The widget token opens nothing else.
	for _, p := range []string{"/api/v1/me", "/api/v1/me/mobile-devices", "/api/v1/overview"} {
		if r := f.bearer(f.phone.WidgetToken, "GET", p, nil); r.Status != 401 {
			t.Errorf("widget token on %s: %d", p, r.Status)
		}
	}
	// Revoking the phone stops the widget at once.
	f.bearer(f.phone.Token, "DELETE", "/api/v1/mobile/self", nil).mustStatus(http.StatusNoContent)
	if r := f.bearer(f.phone.WidgetToken, "GET", path, nil); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("widget token of a revoked phone: %d %q", r.Status, r.ErrorCode())
	}
}

// A summary in the cache is never served to a token that no longer
// authenticates: sign-out in the app and revocation in the panel both take
// effect inside the 10 s the body is cached.
func TestSummaryRevokedTokensGetNoCachedBody(t *testing.T) {
	f := newSummaryFixture(t)
	path := "/api/v1/mobile/summary?devices=" + itoa(f.nas)
	other := f.pair("viewer", "iPad", "ios")
	f.get(f.phone.WidgetToken, "?devices="+itoa(f.nas)) // fills the cache entry
	f.get(other.WidgetToken, "?devices="+itoa(f.nas))   // served from it

	// Signed out in the app.
	f.bearer(f.phone.Token, "DELETE", "/api/v1/mobile/self", nil).mustStatus(http.StatusNoContent)
	for _, tok := range []string{f.phone.WidgetToken, f.phone.Token} {
		if r := f.bearer(tok, "GET", path, nil); r.Status != 401 || r.ErrorCode() != "unauthorized" || strings.Contains(string(r.Body), `"counts"`) {
			t.Fatalf("signed-out phone: %d %s", r.Status, r.Body)
		}
	}
	// Revoked in the web panel.
	f.withCookie(f.login("viewer"), "DELETE", "/api/v1/me/mobile-devices/"+itoa(other.DeviceID), nil).mustStatus(http.StatusNoContent)
	if r := f.bearer(other.WidgetToken, "GET", path, nil); r.Status != 401 || r.ErrorCode() != "unauthorized" || strings.Contains(string(r.Body), `"counts"`) {
		t.Fatalf("revoked phone: %d %s", r.Status, r.Body)
	}
	// A disabled user's phone gets 401 too.
	third := f.pair("operator", "Pixel", "android")
	f.get(third.WidgetToken, "?devices="+itoa(f.nas))
	f.exec(`UPDATE users SET disabled = 1 WHERE id = ?`, third.User.ID)
	if r := f.bearer(third.WidgetToken, "GET", path, nil); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("disabled user: %d %s", r.Status, r.Body)
	}
}

func TestSummaryNeedsPasswordChanged(t *testing.T) {
	f := newSummaryFixture(t)
	f.exec(`UPDATE users SET must_change_password = 1 WHERE id = ?`, f.phone.User.ID)
	if r := f.bearer(f.phone.WidgetToken, "GET", "/api/v1/mobile/summary", nil); r.Status != 403 || r.ErrorCode() != "password_change_required" {
		t.Fatalf("must change password: %d %q", r.Status, r.ErrorCode())
	}
}

func TestSummaryDevicesParameter(t *testing.T) {
	f := newSummaryFixture(t)
	for _, q := range []string{"1,2,3,4,5", "a", "0", "1,,2", "-1", "+1", "1,", "99999999999999999999"} {
		if r := f.bearer(f.phone.WidgetToken, "GET", "/api/v1/mobile/summary?devices="+q, nil); r.Status != 400 || r.ErrorCode() != "bad_request" {
			t.Errorf("devices=%s: %d %q; want 400 bad_request", q, r.Status, r.ErrorCode())
		}
	}
	s, _ := f.get(f.phone.WidgetToken, "?devices=999,"+itoa(f.nas)+","+itoa(f.nas))
	if len(s.Devices) != 1 || s.Devices[0].ID != f.nas {
		t.Fatalf("unknown and repeated ids: %+v", s.Devices)
	}
	// The requested order is kept.
	s, _ = f.get(f.phone.WidgetToken, "?devices="+itoa(f.pi)+","+itoa(f.nas))
	if len(s.Devices) != 2 || s.Devices[0].ID != f.pi || s.Devices[1].ID != f.nas {
		t.Fatalf("order: %+v", s.Devices)
	}
}

func TestSummaryStaysUnderFourKiB(t *testing.T) {
	online := fakeOnline{}
	e := newTestEnv(t, withOnline(online))
	ctx := context.Background()
	var ids []string
	for i := 0; i < 4; i++ {
		id, err := e.Store.CreateDevice(ctx, strings.Repeat("监", 64)+itoa(int64(i)), "", "h"+itoa(int64(i)), "")
		if err != nil {
			t.Fatal(err)
		}
		online[id] = true
		ids = append(ids, itoa(id))
	}
	e.fireAlert(nil, "long", "critical", strings.Repeat("告", 500), e.Clock.Now().UnixMilli())
	phone := e.pair("viewer", "p", "ios")
	r := e.bearer(phone.WidgetToken, "GET", "/api/v1/mobile/summary?devices="+strings.Join(ids, ","), nil).mustStatus(http.StatusOK)
	if len(r.Body) > 4096 {
		t.Fatalf("summary is %d bytes", len(r.Body))
	}
	var s summary
	r.JSON(&s)
	if len(s.Devices) != 4 || utf8.RuneCountInString(s.TopAlert.Title) > 80 || utf8.RuneCountInString(s.Devices[0].Name) > 64 {
		t.Fatalf("truncation: %d devices, title %d runes, name %d runes",
			len(s.Devices), utf8.RuneCountInString(s.TopAlert.Title), utf8.RuneCountInString(s.Devices[0].Name))
	}
}

// encodeSummary drops devices from the end, then shortens the alert title,
// until the body fits.
func TestEncodeSummaryShrinksToFit(t *testing.T) {
	sum := summaryJSON{HubName: "h", Devices: []summaryDevice{}, TopAlert: &summaryAlert{Severity: "critical", Title: strings.Repeat("<", 700)}}
	for i := int64(1); i <= 4; i++ {
		sum.Devices = append(sum.Devices, summaryDevice{ID: i, Name: strings.Repeat("&", 200)})
	}
	body, err := encodeSummary(sum)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > summaryMaxBytes {
		t.Fatalf("%d bytes", len(body))
	}
	if !strings.Contains(string(body), `"devices":[`) || strings.Contains(string(body), `"id":4`) {
		t.Fatalf("the last device was not dropped first: %s", body)
	}

	// Without devices to drop, the title is cut to 20 characters.
	sum.Devices = []summaryDevice{}
	sum.TopAlert.Title = strings.Repeat("<", 1000)
	body, err = encodeSummary(sum)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > summaryMaxBytes || !strings.Contains(string(body), `"title":"`+strings.Repeat(`\u003c`, 20)+`"`) {
		t.Fatalf("%d bytes: %s", len(body), body)
	}
}

// The cache holds at most summaryMaxCacheEntries bodies, so a caller that
// asks for many device lists within 10 s cannot grow it without bound.
func TestSummaryCacheIsBounded(t *testing.T) {
	e := newTestEnv(t)
	phone := e.pair("viewer", "p", "ios")
	for i := 1; i <= summaryMaxCacheEntries+20; i++ {
		e.bearer(phone.WidgetToken, "GET", "/api/v1/mobile/summary?devices="+itoa(int64(i)), nil).mustStatus(http.StatusOK)
	}
	e.svc.cacheMu.Lock()
	n := len(e.svc.cache)
	e.svc.cacheMu.Unlock()
	if n > summaryMaxCacheEntries {
		t.Fatalf("%d cache entries; want at most %d", n, summaryMaxCacheEntries)
	}
	// Once the entries expire they are swept and caching resumes.
	e.Clock.Advance(summaryTTL)
	e.bearer(phone.WidgetToken, "GET", "/api/v1/mobile/summary", nil).mustStatus(http.StatusOK)
	e.svc.cacheMu.Lock()
	n = len(e.svc.cache)
	e.svc.cacheMu.Unlock()
	if n != 1 {
		t.Fatalf("%d cache entries after expiry; want 1", n)
	}
}
