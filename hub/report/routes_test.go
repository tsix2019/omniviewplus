package report

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// routeEnv is a hubtest environment with the report routes registered.
type routeEnv struct {
	t   *testing.T
	h   *hubtest.Env
	svc *Service
	out *fakeSender
}

func newRouteEnv(t *testing.T) *routeEnv {
	t.Helper()
	h := hubtest.New(t)
	out := newFakeSender()
	svc := NewService(h.Store, out, h.Clock, "https://ovp.example.com")
	svc.RegisterRoutes(h.Server)
	return &routeEnv{t: t, h: h, svc: svc, out: out}
}

// do sends a request as role; hubtest checks the response against proto/openapi.yaml.
func (e *routeEnv) do(role auth.Role, method, path string, body any) *hubtest.Response {
	e.t.Helper()
	return e.h.Do(role, method, path, body)
}

// decodeAs checks the status and decodes the JSON body.
func decodeAs[T any](t *testing.T, res *hubtest.Response, status int) T {
	t.Helper()
	if res.Status != status {
		t.Fatalf("status %d, want %d; body: %s", res.Status, status, res.Body)
	}
	var v T
	if err := json.Unmarshal(res.Body, &v); err != nil {
		t.Fatalf("decode: %v; body: %s", err, res.Body)
	}
	return v
}

func (e *routeEnv) auditCount(action string) int {
	e.t.Helper()
	var n int
	if err := e.h.Store.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = ?`, action).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// moveClockTo advances the harness clock to at (hubtest starts at StartMS, in 2026).
func (e *routeEnv) moveClockTo(at time.Time) {
	e.t.Helper()
	d := at.Sub(e.h.Clock.Now())
	if d < 0 {
		e.t.Fatalf("cannot move the clock back to %s", at)
	}
	e.h.Clock.Advance(d)
}

// setRollupMark records the hourly rollup watermark the maintenance runner
// would write; hubtest does not run the runner (decision P5-h).
func (e *routeEnv) setRollupMark(ms int64) {
	e.t.Helper()
	if err := e.h.Store.SetSetting(context.Background(), "maint.rollup_1h", strconv.FormatInt(ms, 10)); err != nil {
		e.t.Fatal(err)
	}
}

// seed writes the Task 9 fixture, moves the clock to Monday 09:00 after the
// fixture week and marks that week as rolled up.
func (e *routeEnv) seed() fixture {
	e.t.Helper()
	f := seedFixture(e.t, e.h.Store)
	e.moveClockTo(f.now)
	e.setRollupMark(f.end + 2*hourMS)
	return f
}

func (e *routeEnv) create(body map[string]any) reportJSON {
	e.t.Helper()
	return decodeAs[reportJSON](e.t, e.do(auth.RoleOperator, http.MethodPost, "/api/v1/reports", body), http.StatusCreated)
}

func TestReportRoutesCRUD(t *testing.T) {
	e := newRouteEnv(t)
	ctx := context.Background()
	ch, err := e.h.Store.CreateChannel(ctx, &store.Channel{Name: "ops mail", Type: "email", ConfigEnc: []byte("sealed"),
		Enabled: true, MinSeverity: "info", CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	dev, err := e.h.Store.CreateDevice(ctx, "web-1", "prod", "hash-web-1", "")
	if err != nil {
		t.Fatal(err)
	}

	// Only the required fields: every default of the reports table applies.
	minimal := e.create(map[string]any{"name": "  Weekly ops  ", "period": "weekly", "scope_type": "global"})
	want := reportJSON{ID: minimal.ID, Name: "Weekly ops", Period: "weekly", SendWeekday: 1, SendDay: 1, SendMinute: 540,
		TZ: "UTC", ScopeType: "global", ScopeValue: "", ChannelIDs: []int64{}, Locale: "en", Enabled: true,
		LastSentAt: nil, CreatedAt: hubtest.StartMS}
	if !reflect.DeepEqual(minimal, want) {
		t.Fatalf("created = %+v\nwant      %+v", minimal, want)
	}

	// Every field given; send_minute 0 (midnight) is kept, not replaced by
	// the default. The group name is trimmed like a rule's, duplicate
	// channel ids are dropped.
	full := e.create(map[string]any{
		"name": "Monthly prod", "period": "monthly", "send_weekday": 7, "send_day": 28, "send_minute": 0,
		"tz": "Asia/Shanghai", "scope_type": "group", "scope_value": " prod ", "channel_ids": []int64{ch, ch},
		"locale": "zh-CN", "enabled": false,
	})
	if full.SendWeekday != 7 || full.SendDay != 28 || full.SendMinute != 0 || full.TZ != "Asia/Shanghai" ||
		full.ScopeValue != "prod" || !reflect.DeepEqual(full.ChannelIDs, []int64{ch}) || full.Locale != "zh-CN" || full.Enabled {
		t.Fatalf("full = %+v", full)
	}
	if n := e.auditCount("report.create"); n != 2 {
		t.Fatalf("report.create audited %d times", n)
	}
	stored, err := e.h.Store.GetReport(ctx, full.ID)
	if err != nil || stored.ScopeValue != "prod" || !reflect.DeepEqual(stored.ChannelIDs, []int64{ch}) {
		t.Fatalf("stored = %+v (%v)", stored, err)
	}

	res := e.do(auth.RoleOperator, http.MethodGet, "/api/v1/reports", nil)
	list := decodeAs[listJSON[reportJSON]](t, res, http.StatusOK)
	if len(list.Items) != 2 || list.Items[0].ID != minimal.ID || list.Items[1].ID != full.ID {
		t.Fatalf("list = %+v", list.Items)
	}
	if !bytes.Contains(res.Body, []byte(`"next_cursor":null`)) {
		t.Fatalf("next_cursor must be null: %s", res.Body)
	}

	// PUT replaces the definition and keeps created_at and last_sent_at.
	if err := e.h.Store.SetReportSent(ctx, minimal.ID, hubtest.StartMS+1000, hubtest.StartMS-7*24*3600*1000, hubtest.StartMS); err != nil {
		t.Fatal(err)
	}
	e.h.Clock.Advance(time.Hour)
	path := fmt.Sprintf("/api/v1/reports/%d", minimal.ID)
	upd := decodeAs[reportJSON](t, e.do(auth.RoleOperator, http.MethodPut, path, map[string]any{
		"name": "web-1 weekly", "period": "weekly", "send_weekday": 3, "scope_type": "device",
		"scope_value": strconv.FormatInt(dev, 10), "tz": "Europe/Berlin",
	}), http.StatusOK)
	if upd.Name != "web-1 weekly" || upd.SendWeekday != 3 || upd.ScopeType != "device" || upd.TZ != "Europe/Berlin" ||
		upd.CreatedAt != hubtest.StartMS || !upd.Enabled || upd.LastSentAt == nil || *upd.LastSentAt != hubtest.StartMS+1000 {
		t.Fatalf("updated = %+v", upd)
	}
	if n := e.auditCount("report.update"); n != 1 {
		t.Fatalf("report.update audited %d times", n)
	}
	if res := e.do(auth.RoleOperator, http.MethodPut, "/api/v1/reports/9999", map[string]any{
		"name": "x", "period": "weekly", "scope_type": "global"}); res.Status != http.StatusNotFound || res.ErrorCode() != "not_found" {
		t.Fatalf("PUT unknown: %d %s", res.Status, res.ErrorCode())
	}
	// An invalid PUT changes nothing.
	if res := e.do(auth.RoleOperator, http.MethodPut, path, map[string]any{
		"name": "x", "period": "daily", "scope_type": "global"}); res.Status != http.StatusBadRequest {
		t.Fatalf("invalid PUT: %d %s", res.Status, res.Body)
	}
	if r, err := e.h.Store.GetReport(ctx, minimal.ID); err != nil || r.Name != "web-1 weekly" {
		t.Fatalf("after an invalid PUT: %+v (%v)", r, err)
	}

	// DELETE.
	delPath := fmt.Sprintf("/api/v1/reports/%d", full.ID)
	if res := e.do(auth.RoleOperator, http.MethodDelete, delPath, nil); res.Status != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", res.Status, res.Body)
	}
	if res := e.do(auth.RoleOperator, http.MethodDelete, delPath, nil); res.Status != http.StatusNotFound || res.ErrorCode() != "not_found" {
		t.Fatalf("second DELETE: %d %s", res.Status, res.ErrorCode())
	}
	if n := e.auditCount("report.delete"); n != 1 {
		t.Fatalf("report.delete audited %d times", n)
	}
}

func TestReportRoutesValidation(t *testing.T) {
	e := newRouteEnv(t)
	ctx := context.Background()
	app1, err := e.h.Store.CreateChannel(ctx, &store.Channel{Name: "phones", Type: "app", ConfigEnc: []byte("sealed"),
		Enabled: true, MinSeverity: "info", CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	app2, err := e.h.Store.CreateChannel(ctx, &store.Channel{Name: "more phones", Type: "app", ConfigEnc: []byte("sealed"),
		Enabled: true, MinSeverity: "info", CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	mail, err := e.h.Store.CreateChannel(ctx, &store.Channel{Name: "mail", Type: "email", ConfigEnc: []byte("sealed"),
		Enabled: true, MinSeverity: "info", CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	base := func(over map[string]any) map[string]any {
		body := map[string]any{"name": "Weekly ops", "period": "weekly", "scope_type": "global"}
		for k, v := range over {
			body[k] = v
		}
		return body
	}
	cases := map[string]map[string]any{
		"empty name":             base(map[string]any{"name": "   "}),
		"only control chars":     base(map[string]any{"name": "\u202e\u0007"}),
		"long name":              base(map[string]any{"name": strings.Repeat("x", 101)}),
		"long name in bytes":     base(map[string]any{"name": strings.Repeat("周", 34)}), // 102 bytes, 34 characters
		"period":                 base(map[string]any{"period": "daily"}),
		"no period":              base(map[string]any{"period": ""}),
		"weekday 8":              base(map[string]any{"send_weekday": 8}),
		"weekday -1":             base(map[string]any{"send_weekday": -1}),
		"day 29":                 base(map[string]any{"send_day": 29}),
		"day -1":                 base(map[string]any{"send_day": -1}),
		"minute 1440":            base(map[string]any{"send_minute": 1440}),
		"minute -1":              base(map[string]any{"send_minute": -1}),
		"unknown zone":           base(map[string]any{"tz": "Mars/Olympus_Mons"}),
		"Local zone":             base(map[string]any{"tz": "Local"}),
		"zone path variant":      base(map[string]any{"tz": "Asia//Shanghai"}),
		"global with value":      base(map[string]any{"scope_value": "prod"}),
		"group without name":     base(map[string]any{"scope_type": "group"}),
		"group name too long":    base(map[string]any{"scope_type": "group", "scope_value": strings.Repeat("g", 65)}),
		"device not a number":    base(map[string]any{"scope_type": "device", "scope_value": "web-1"}),
		"device missing":         base(map[string]any{"scope_type": "device", "scope_value": "9999"}),
		"scope type":             base(map[string]any{"scope_type": "planet"}),
		"unknown channel":        base(map[string]any{"channel_ids": []int64{9999}}),
		"one unknown channel":    base(map[string]any{"channel_ids": []int64{mail, 9999}}),
		"only app channels":      base(map[string]any{"channel_ids": []int64{app1, app2}}),
		"locale":                 base(map[string]any{"locale": "fr"}),
		"wrong type":             base(map[string]any{"send_day": "1"}),
		"not an object":          {"name": []string{"x"}},
		"send_minute not number": base(map[string]any{"send_minute": "540"}),
	}
	for name, body := range cases {
		res := e.do(auth.RoleOperator, http.MethodPost, "/api/v1/reports", body)
		if res.Status != http.StatusBadRequest || res.ErrorCode() != "bad_request" {
			t.Errorf("%s: status %d code %q, want 400 bad_request; body: %s", name, res.Status, res.ErrorCode(), res.Body)
		}
	}
	if n := e.auditCount("report.create"); n != 0 {
		t.Fatalf("%d reports were created by invalid requests", n)
	}
	if reports, err := e.h.Store.ListReports(ctx); err != nil || len(reports) != 0 {
		t.Fatalf("%d reports stored (%v)", len(reports), err)
	}

	// Accepted: app channels next to an email channel; a name of exactly
	// 100 bytes; control and bidi characters removed from the name.
	ok := e.create(base(map[string]any{"channel_ids": []int64{app1, mail}, "name": strings.Repeat("周", 33) + "x"}))
	if !reflect.DeepEqual(ok.ChannelIDs, []int64{app1, mail}) || len(ok.Name) != 100 {
		t.Fatalf("created = %+v", ok)
	}
	cleaned := e.create(base(map[string]any{"name": " Weekly\u202e ops\u0007 "}))
	if cleaned.Name != "Weekly ops" {
		t.Fatalf("name = %q, want the cleaned %q", cleaned.Name, "Weekly ops")
	}
}

// TestReportNameKeepsTheSubjectShort: the longest accepted name, in a
// script that Q-encodes to the most characters, keeps the mail Subject line
// (notify's email channel Q-encodes Subject(msg) and does not fold it)
// below the 998 characters of RFC 5322.
func TestReportNameKeepsTheSubjectShort(t *testing.T) {
	name := strings.Repeat("周", maxNameBytes/3)
	for _, loc := range Locales() {
		for _, period := range []string{"weekly", "monthly"} {
			doc := &Doc{Name: name, Period: period, Locale: loc, PeriodStart: 1803859200000, PeriodEnd: 1804464000000, TZ: "Pacific/Chatham"}
			out, err := Render(doc, "")
			if err != nil {
				t.Fatal(err)
			}
			subject := notify.Message{Event: notify.EventReport, Title: out.Title}.Subject()
			line := "Subject: " + mime.QEncoding.Encode("utf-8", subject)
			if len(line) > 998 {
				t.Errorf("%s %s: Subject line of %d characters", loc, period, len(line))
			}
		}
	}
}

func TestReportRoutesSendNowAndHistory(t *testing.T) {
	e := newRouteEnv(t)
	f := e.seed()

	created := e.create(map[string]any{"name": "Weekly ops", "period": "weekly", "scope_type": "global"})
	sendPath := fmt.Sprintf("/api/v1/reports/%d/send-now", created.ID)

	got := decodeAs[Doc](t, e.do(auth.RoleOperator, http.MethodPost, sendPath, nil), http.StatusOK)
	want := wantGlobal(f)
	want.ReportID = created.ID
	if !reflect.DeepEqual(&got, want) {
		t.Fatalf("send-now doc =\n%s\nwant\n%s", showDoc(&got), showDoc(want))
	}
	m := e.out.one(t)
	if m.msg.Title != "Weekly report: Weekly ops (2027-02-22 – 2027-02-28)" ||
		m.msg.URL != fmt.Sprintf("https://ovp.example.com/settings/reports/%d/history?period=%d", created.ID, f.start) {
		t.Fatalf("message = %q %q", m.msg.Title, m.msg.URL)
	}
	if n := e.auditCount("report.send_now"); n != 1 {
		t.Fatalf("report.send_now audited %d times", n)
	}

	// A second request within a minute is refused and sends nothing (B7).
	if res := e.do(auth.RoleOperator, http.MethodPost, sendPath, nil); res.Status != http.StatusTooManyRequests ||
		res.ErrorCode() != "rate_limited" {
		t.Fatalf("second send-now: %d %s", res.Status, res.Body)
	}
	e.out.none(t)

	// Sending again a minute later replaces the stored document of the same period.
	e.h.Clock.Advance(SendNowInterval)
	decodeAs[Doc](t, e.do(auth.RoleOperator, http.MethodPost, sendPath, nil), http.StatusOK)
	e.out.one(t)
	if n := e.auditCount("report.send_now"); n != 2 {
		t.Fatalf("report.send_now audited %d times", n)
	}
	histPath := fmt.Sprintf("/api/v1/reports/%d/history", created.ID)
	res := e.do(auth.RoleOperator, http.MethodGet, histPath, nil)
	hist := decodeAs[listJSON[Doc]](t, res, http.StatusOK)
	want.GeneratedAt = e.h.Clock.Now().UnixMilli()
	if len(hist.Items) != 1 || !reflect.DeepEqual(&hist.Items[0], want) {
		t.Fatalf("history = %+v", hist.Items)
	}
	if !bytes.Contains(res.Body, []byte(`"next_cursor":null`)) {
		t.Fatalf("next_cursor must be null: %s", res.Body)
	}

	// Send-now does not count as the scheduled send.
	list := decodeAs[listJSON[reportJSON]](t, e.do(auth.RoleOperator, http.MethodGet, "/api/v1/reports", nil), http.StatusOK)
	if list.Items[0].LastSentAt != nil {
		t.Fatalf("send-now set last_sent_at = %d", *list.Items[0].LastSentAt)
	}

	for _, p := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/reports/9999/send-now"},
		{http.MethodGet, "/api/v1/reports/9999/history"},
		{http.MethodGet, "/api/v1/reports/abc/history"},
		{http.MethodGet, "/api/v1/reports/01/history"},
		{http.MethodPut, "/api/v1/reports/+1"},
	} {
		if res := e.do(auth.RoleOperator, p.method, p.path, nil); res.Status != http.StatusNotFound || res.ErrorCode() != "not_found" {
			t.Errorf("%s %s: %d %q", p.method, p.path, res.Status, res.ErrorCode())
		}
	}
}

// TestReportRoutesSendNowRefusals: every SendNow error has its own status
// and code, never a 500, and nothing is sent, stored or audited.
func TestReportRoutesSendNowRefusals(t *testing.T) {
	e := newRouteEnv(t)
	f := e.seed()
	ctx := context.Background()
	sendNow := func(id int64) *hubtest.Response {
		t.Helper()
		return e.do(auth.RoleOperator, http.MethodPost, fmt.Sprintf("/api/v1/reports/%d/send-now", id), nil)
	}
	expect := func(name string, res *hubtest.Response, status int, code string) {
		t.Helper()
		if res.Status != status || res.ErrorCode() != code {
			t.Errorf("%s: %d %s, want %d %s", name, res.Status, res.Body, status, code)
		}
	}

	disabled := e.create(map[string]any{"name": "Off", "period": "weekly", "scope_type": "global", "enabled": false})
	expect("disabled", sendNow(disabled.ID), http.StatusConflict, "report_disabled")

	badZone := e.create(map[string]any{"name": "Bad zone", "period": "weekly", "scope_type": "global"})
	fxExec(t, e.h.Store, `UPDATE reports SET tz = 'Local' WHERE id = ?`, badZone.ID) // not through the API
	expect("bad schedule", sendNow(badZone.ID), http.StatusConflict, "invalid_schedule")

	ok := e.create(map[string]any{"name": "Weekly ops", "period": "weekly", "scope_type": "global"})
	e.setRollupMark(f.end + hourMS) // behind: the last hour of the week may still change
	res := sendNow(ok.ID)
	expect("rolling up", res, http.StatusConflict, "rolling_up")
	if !strings.Contains(string(res.Body), "still being rolled up") {
		t.Errorf("rolling up message: %s", res.Body)
	}

	changed := e.create(map[string]any{"name": "Edited", "period": "weekly", "scope_type": "global"})
	e.setRollupMark(f.end + 2*hourMS)
	e.svc.testHook = func(step string) error {
		if step == "built" {
			e.svc.testHook = nil
			fxExec(t, e.h.Store, `UPDATE reports SET name = 'Edited meanwhile' WHERE id = ?`, changed.ID)
		}
		return nil
	}
	expect("changed", sendNow(changed.ID), http.StatusConflict, "report_changed")

	e.out.none(t)
	if n := e.auditCount("report.send_now"); n != 0 {
		t.Fatalf("report.send_now audited %d times for refused requests", n)
	}
	for _, id := range []int64{disabled.ID, badZone.ID, ok.ID, changed.ID} {
		if docs, err := e.h.Store.ListReportDocs(ctx, id); err != nil || len(docs) != 0 {
			t.Fatalf("report %d: %d documents stored (%v)", id, len(docs), err)
		}
	}
}

// TestReportMutationsWaitForAGeneration: a report deleted and re-created
// through the API while the scheduler generates it, so that the new report
// takes the same id, inherits neither the old report's document nor its
// last_sent_at. The API's writes wait for the generation (Service.mu),
// which then completes for the old report, as it was when it started.
func TestReportMutationsWaitForAGeneration(t *testing.T) {
	for _, step := range []string{"built", "saved"} {
		t.Run(step, func(t *testing.T) {
			e := newRouteEnv(t)
			f := e.seed()
			ctx := context.Background()
			old := e.create(map[string]any{"name": "Old", "period": "weekly", "scope_type": "global",
				"send_minute": 9 * 60})
			fxExec(t, e.h.Store, `UPDATE reports SET created_at = ? WHERE id = ?`, f.end-14*24*hourMS, old.ID)

			var wg sync.WaitGroup
			var replaced reportJSON
			e.svc.testHook = func(s string) error {
				if s != step {
					return nil
				}
				e.svc.testHook = nil
				wg.Add(1)
				done := make(chan struct{})
				go func() {
					defer wg.Done()
					defer close(done)
					path := fmt.Sprintf("/api/v1/reports/%d", old.ID)
					if res := e.h.DoRaw(auth.RoleOperator, http.MethodDelete, path, nil); res.Status != http.StatusNoContent {
						t.Errorf("DELETE: %d %s", res.Status, res.Body)
						return
					}
					res := e.h.DoRaw(auth.RoleOperator, http.MethodPost, "/api/v1/reports",
						map[string]any{"name": "New", "period": "weekly", "scope_type": "global", "channel_ids": []int64{}})
					if res.Status != http.StatusCreated {
						t.Errorf("POST: %d %s", res.Status, res.Body)
						return
					}
					_ = json.Unmarshal(res.Body, &replaced)
				}()
				// Without the lock the requests would finish here, inside the generation.
				select {
				case <-done:
				case <-time.After(300 * time.Millisecond):
				}
				return nil
			}
			e.svc.Tick(ctx)
			wg.Wait()

			if replaced.ID != old.ID {
				t.Fatalf("the new report got id %d, not the reused %d", replaced.ID, old.ID)
			}
			m := e.out.one(t) // the old report, generated before the change
			if !strings.Contains(m.msg.Title, "Old") {
				t.Fatalf("sent %q", m.msg.Title)
			}
			r, err := e.h.Store.GetReport(ctx, replaced.ID)
			if err != nil || r.Name != "New" || r.LastSentAt != nil {
				t.Fatalf("new report = %+v (%v), want it without last_sent_at", r, err)
			}
			if docs, err := e.h.Store.ListReportDocs(ctx, replaced.ID); err != nil || len(docs) != 0 {
				t.Fatalf("the new report inherited %d documents (%v)", len(docs), err)
			}
		})
	}
}

// TestReportRoutesRoles: every report route needs the operator role; a
// read-only token may read but not change anything.
func TestReportRoutesRoles(t *testing.T) {
	e := newRouteEnv(t)
	created := e.create(map[string]any{"name": "Weekly ops", "period": "weekly", "scope_type": "global"})
	id := strconv.FormatInt(created.ID, 10)
	body := map[string]any{"name": "Weekly ops", "period": "weekly", "scope_type": "global"}
	cases := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/reports", nil},
		{http.MethodPost, "/api/v1/reports", body},
		{http.MethodPut, "/api/v1/reports/" + id, body},
		{http.MethodPost, "/api/v1/reports/" + id + "/send-now", nil},
		{http.MethodGet, "/api/v1/reports/" + id + "/history", nil},
		{http.MethodDelete, "/api/v1/reports/" + id, nil}, // last: it removes the report
	}
	for _, c := range cases {
		if res := e.do(hubtest.Anonymous, c.method, c.path, c.body); res.Status != http.StatusUnauthorized {
			t.Errorf("%s %s anonymous: %d, want 401", c.method, c.path, res.Status)
		}
		if res := e.do(auth.RoleViewer, c.method, c.path, c.body); res.Status != http.StatusForbidden {
			t.Errorf("%s %s as viewer: %d, want 403", c.method, c.path, res.Status)
		}
		ro := e.do(hubtest.ReadOnly, c.method, c.path, c.body)
		if c.method == http.MethodGet && ro.Status != http.StatusOK {
			t.Errorf("%s %s with a read-only token: %d, want 200", c.method, c.path, ro.Status)
		}
		if c.method != http.MethodGet && ro.Status != http.StatusForbidden {
			t.Errorf("%s %s with a read-only token: %d, want 403", c.method, c.path, ro.Status)
		}
		for _, role := range []auth.Role{auth.RoleOperator, auth.RoleAdmin} {
			if res := e.do(role, c.method, c.path, c.body); res.Status == http.StatusUnauthorized || res.Status == http.StatusForbidden {
				t.Errorf("%s %s as %s: %d", c.method, c.path, role, res.Status)
			}
		}
	}
}
