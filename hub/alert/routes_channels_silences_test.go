package alert

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
)

type channelBody struct {
	ID          int64          `json:"id"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Config      map[string]any `json:"config"`
	Enabled     bool           `json:"enabled"`
	MinSeverity string         `json:"min_severity"`
	CreatedAt   int64          `json:"created_at"`
}

// hookServer records the requests a webhook channel makes.
type hookServer struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []hookRequest
}

type hookRequest struct{ query, signature string }

func newHookServer(t *testing.T) *hookServer {
	t.Helper()
	h := &hookServer{}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.reqs = append(h.reqs, hookRequest{r.URL.RawQuery, r.Header.Get("X-OVP-Signature")})
		h.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *hookServer) take() []hookRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.reqs
	h.reqs = nil
	return out
}

func TestChannelsAPI(t *testing.T) {
	e := newAPIEnv(t)
	hook := newHookServer(t)
	op := auth.RoleOperator

	list := into[listJSON[channelBody]](t, e.call(op, "GET", "/api/v1/channels", nil), 200)
	if list.Items == nil || len(list.Items) != 0 || list.NextCursor != nil {
		t.Fatalf("empty list must be {items: [], next_cursor: null}: %+v", list)
	}

	created := into[channelBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{
		"name": " ops hook ", "type": "webhook",
		"config": map[string]any{"url": hook.URL + "/hook?token=abc", "secret": "whsec-plain"},
	}), 201)
	if created.ID == 0 || created.Name != "ops hook" || created.Type != "webhook" || !created.Enabled ||
		created.MinSeverity != "info" || created.CreatedAt != e.clk.Now().UnixMilli() {
		t.Fatalf("unexpected created channel: %+v", created)
	}
	if created.Config["url"] != hook.URL+"/********?********" || created.Config["secret"] != "********" {
		t.Fatalf("secrets not masked: %+v", created.Config)
	}

	// The config is encrypted at rest.
	var enc []byte
	if err := e.st.Reader().QueryRow(`SELECT config_enc FROM channels WHERE id=?`, created.ID).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(enc, []byte("whsec-plain")) || bytes.Contains(enc, []byte("token=abc")) {
		t.Fatal("channel config is stored in plaintext")
	}

	path := fmt.Sprintf("/api/v1/channels/%d", created.ID)
	good := map[string]any{"url": hook.URL + "/hook"}
	bad := map[string]any{
		"unknown type":            map[string]any{"name": "a", "type": "pager", "config": good},
		"missing type":            map[string]any{"name": "a", "config": good},
		"empty name":              map[string]any{"name": " ", "type": "webhook", "config": good},
		"missing config":          map[string]any{"name": "a", "type": "webhook"},
		"config not an object":    map[string]any{"name": "a", "type": "webhook", "config": "x"},
		"config rejected by type": map[string]any{"name": "a", "type": "webhook", "config": map[string]any{"url": "ftp://example.com"}},
		"unknown config field":    map[string]any{"name": "a", "type": "webhook", "config": map[string]any{"url": hook.URL, "colour": "red"}},
		"unknown min severity":    map[string]any{"name": "a", "type": "webhook", "config": good, "min_severity": "fatal"},
		"masked secret on create": map[string]any{"name": "a", "type": "webhook", "config": map[string]any{"url": hook.URL, "secret": "********"}},
	}
	for name, body := range bad {
		if rec := e.call(op, "POST", "/api/v1/channels", body); rec.Status != 400 {
			t.Errorf("%s: status %d, want 400; body: %s", name, rec.Status, string(rec.Body))
		}
	}
	rec := e.call(op, "POST", "/api/v1/channels", map[string]any{"name": "ops hook", "type": "webhook", "config": good})
	if body := into[errorBody](t, rec, 409); body.Error.Code != "conflict" {
		t.Fatalf("error code %q, want conflict", body.Error.Code)
	}

	// Update with the masked values sent back: the stored secrets are kept.
	updated := into[channelBody](t, e.call(op, "PUT", path, map[string]any{
		"name": "ops hook 2", "enabled": false, "min_severity": "critical", "config": created.Config,
	}), 200)
	if updated.ID != created.ID || updated.Name != "ops hook 2" || updated.Enabled || updated.MinSeverity != "critical" ||
		updated.Type != "webhook" || updated.Config["secret"] != "********" || updated.CreatedAt != created.CreatedAt {
		t.Fatalf("unexpected updated channel: %+v", updated)
	}

	// A test message goes out even though the channel is disabled, signed with
	// the preserved secret and sent to the preserved query string.
	result := into[channelTestJSON](t, e.call(op, "POST", path+"/test", nil), 200)
	if !result.OK || result.Error != "" {
		t.Fatalf("test result: %+v", result)
	}
	reqs := hook.take()
	if len(reqs) != 1 || reqs[0].query != "token=abc" || !strings.HasPrefix(reqs[0].signature, "sha256=") {
		t.Fatalf("hook requests: %+v", reqs)
	}

	for name, body := range map[string]any{
		"type change":                      map[string]any{"name": "ops hook 2", "type": "ntfy", "config": created.Config},
		"address changed but still masked": map[string]any{"name": "ops hook 2", "config": map[string]any{"url": "http://example.com/********?********"}},
	} {
		if rec := e.call(op, "PUT", path, body); rec.Status != 400 {
			t.Errorf("%s: status %d, want 400; body: %s", name, rec.Status, string(rec.Body))
		}
	}
	into[errorBody](t, e.call(op, "PUT", "/api/v1/channels/9999", map[string]any{"name": "x", "config": good}), 404)
	into[errorBody](t, e.call(op, "POST", "/api/v1/channels/9999/test", nil), 404)

	// A failed delivery is a 200 with the reason, and the reason never leaks the query string.
	// (Tests of one channel are at least minTestInterval apart.)
	hook.Close()
	e.clk.Advance(minTestInterval)
	result = into[channelTestJSON](t, e.call(op, "POST", path+"/test", nil), 200)
	if result.OK || result.Error == "" || strings.Contains(result.Error, "token=abc") {
		t.Fatalf("failed test result: %+v", result)
	}

	list = into[listJSON[channelBody]](t, e.call(op, "GET", "/api/v1/channels", nil), 200)
	if len(list.Items) != 1 || list.Items[0].Name != "ops hook 2" || list.Items[0].Config["secret"] != "********" {
		t.Fatalf("list: %+v", list.Items)
	}

	// Deleting a channel removes it from the rules that named it.
	ruleID := e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Threshold: 90, ChannelIDs: []int64{created.ID}})
	if rec := e.call(op, "DELETE", path, nil); rec.Status != 204 || len(rec.Body) != 0 {
		t.Fatalf("delete: %d %q", rec.Status, string(rec.Body))
	}
	rule, err := e.st.GetAlertRule(t.Context(), ruleID)
	if err != nil || len(rule.ChannelIDs) != 0 {
		t.Fatalf("rule still points at the deleted channel: %+v, %v", rule, err)
	}
	into[errorBody](t, e.call(op, "DELETE", path, nil), 404)

	for _, action := range []string{"channel.create", "channel.update", "channel.test", "channel.delete"} {
		if e.auditCount(action) == 0 {
			t.Errorf("no audit entry for %s", action)
		}
	}
	// The audit log must not contain channel secrets.
	var leaks int
	err = e.st.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE detail LIKE '%whsec%' OR detail LIKE '%token=abc%'`).Scan(&leaks)
	if err != nil || leaks != 0 {
		t.Fatalf("audit log leaks channel secrets: %d rows, err %v", leaks, err)
	}
}

func TestSilencesAPI(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "edge")
	now := e.clk.Now().UnixMilli()
	hour := time.Hour.Milliseconds()

	list := into[listJSON[silenceJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/silences", nil), 200)
	if list.Items == nil || len(list.Items) != 0 || list.NextCursor != nil {
		t.Fatalf("empty list must be {items: [], next_cursor: null}: %+v", list)
	}

	// starts_at omitted: the silence starts now.
	global := into[silenceJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/silences", map[string]any{
		"scope_type": "global", "ends_at": now + hour, "reason": "maintenance window"}), 201)
	if global.ID == 0 || global.StartsAt != now || global.EndsAt != now+hour || global.Reason != "maintenance window" ||
		global.CreatedBy != "operator" || global.CreatedAt != now || global.ScopeValue != "" {
		t.Fatalf("unexpected silence: %+v", global)
	}
	scheduled := into[silenceJSON](t, e.call(auth.RoleAdmin, "POST", "/api/v1/silences", map[string]any{
		"scope_type": "device", "scope_value": fmt.Sprint(dev), "starts_at": now + hour, "ends_at": now + 2*hour}), 201)
	if scheduled.StartsAt != now+hour || scheduled.ScopeValue != fmt.Sprint(dev) || scheduled.CreatedBy != "admin" {
		t.Fatalf("unexpected scheduled silence: %+v", scheduled)
	}

	bad := map[string]any{
		"missing ends_at":        map[string]any{"scope_type": "global"},
		"ends in the past":       map[string]any{"scope_type": "global", "starts_at": now - 2*hour, "ends_at": now - hour},
		"ends before it starts":  map[string]any{"scope_type": "global", "starts_at": now + 2*hour, "ends_at": now + hour},
		"negative starts_at":     map[string]any{"scope_type": "global", "starts_at": -1, "ends_at": now + hour},
		"longer than 366 days":   map[string]any{"scope_type": "global", "ends_at": now + 367*24*hour},
		"unknown scope":          map[string]any{"scope_type": "tenant", "ends_at": now + hour},
		"group without a name":   map[string]any{"scope_type": "group", "ends_at": now + hour},
		"device that is missing": map[string]any{"scope_type": "device", "scope_value": "999", "ends_at": now + hour},
		"reason too long":        map[string]any{"scope_type": "global", "ends_at": now + hour, "reason": strings.Repeat("x", 201)},
		"unknown field":          map[string]any{"scope_type": "global", "ends_at": now + hour, "colour": "red"},
	}
	for name, body := range bad {
		if rec := e.call(auth.RoleOperator, "POST", "/api/v1/silences", body); rec.Status != 400 {
			t.Errorf("%s: status %d, want 400; body: %s", name, rec.Status, string(rec.Body))
		}
	}

	list = into[listJSON[silenceJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/silences", nil), 200)
	if len(list.Items) != 2 || list.Items[0].ID != scheduled.ID || list.Items[1].ID != global.ID {
		t.Fatalf("list: %+v", list.Items)
	}

	// An alert that fires inside the silence is recorded but not announced...
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Threshold: 90, RepeatSec: 1800})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if len(e.firing()) != 1 {
		t.Fatalf("alert was not recorded during the silence")
	}
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("notified during a silence: %+v", sent)
	}
	// ...and announced once the silence is deleted.
	if rec := e.call(auth.RoleOperator, "DELETE", fmt.Sprintf("/api/v1/silences/%d", global.ID), nil); rec.Status != 204 || len(rec.Body) != 0 {
		t.Fatalf("delete: %d %q", rec.Status, string(rec.Body))
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if got := eventsOf(e.out.take()); len(got) != 1 || got[0] != "fired" {
		t.Fatalf("sent %v after the silence was deleted, want [fired]", got)
	}
	into[errorBody](t, e.call(auth.RoleOperator, "DELETE", fmt.Sprintf("/api/v1/silences/%d", global.ID), nil), 404)

	// A silence that has ended drops out of the list.
	e.clk.Advance(3 * time.Hour)
	list = into[listJSON[silenceJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/silences", nil), 200)
	if len(list.Items) != 0 {
		t.Fatalf("ended silences are still listed: %+v", list.Items)
	}

	for _, action := range []string{"silence.create", "silence.delete"} {
		if e.auditCount(action) == 0 {
			t.Errorf("no audit entry for %s", action)
		}
	}
}

func TestRolesChannelsAndSilences(t *testing.T) {
	e := newAPIEnv(t)
	hook := newHookServer(t)
	channel := map[string]any{"name": "hook", "type": "webhook", "config": map[string]any{"url": hook.URL}}
	silence := map[string]any{"scope_type": "global", "ends_at": e.clk.Now().UnixMilli() + time.Hour.Milliseconds()}

	e.checkRoles([]roleCase{
		{"GET", "/api/v1/channels", nil, auth.RoleOperator},
		{"POST", "/api/v1/channels", channel, auth.RoleOperator},
		{"PUT", "/api/v1/channels/9999", channel, auth.RoleOperator},
		{"DELETE", "/api/v1/channels/9999", nil, auth.RoleOperator},
		{"POST", "/api/v1/channels/9999/test", nil, auth.RoleOperator},
		{"GET", "/api/v1/silences", nil, auth.RoleViewer},
		{"POST", "/api/v1/silences", silence, auth.RoleOperator},
		{"DELETE", "/api/v1/silences/9999", nil, auth.RoleOperator},
	})
}

// storedConfig returns the sealed config of a channel and its decrypted form.
func (e *apiEnv) storedConfig(id int64) ([]byte, map[string]any) {
	e.t.Helper()
	c, err := e.st.GetChannel(e.t.Context(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	raw, err := e.eng.disp.OpenConfig(c.ConfigEnc)
	if err != nil {
		e.t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		e.t.Fatalf("stored config %s: %v", raw, err)
	}
	return c.ConfigEnc, m
}

// assertNoSecrets fails if any of the plaintext secrets appears in b.
func assertNoSecrets(t *testing.T, what string, b []byte, secrets []string) {
	t.Helper()
	for _, s := range secrets {
		if bytes.Contains(b, []byte(s)) {
			t.Errorf("%s leaks %q: %s", what, s, b)
		}
	}
}

func TestChannelResponsesMaskEverySecret(t *testing.T) {
	e := newAPIEnv(t)
	op := auth.RoleOperator
	secrets := []string{"feishu-token-123", "feishu-secret", "tg-token-456", "ntfyuser", "ntfypass", "tk_ntfy_token", "smtp-pass"}
	inputs := []map[string]any{
		{"name": "feishu", "type": "feishu", "config": map[string]any{
			"webhook": "https://open.feishu.cn/open-apis/bot/v2/hook/feishu-token-123", "secret": "feishu-secret"}},
		{"name": "telegram", "type": "telegram", "config": map[string]any{"bot_token": "123456:tg-token-456", "chat_id": "42"}},
		{"name": "ntfy", "type": "ntfy", "config": map[string]any{
			"server": "https://ntfyuser:ntfypass@ntfy.example.com", "topic": "alerts", "token": "tk_ntfy_token"}},
		{"name": "email", "type": "email", "config": map[string]any{
			"host": "smtp.example.com", "port": 587, "username": "mailer", "password": "smtp-pass",
			"from": "ovp@example.com", "to": []string{"ops@example.com"}}},
	}
	byName := map[string]channelBody{}
	for _, in := range inputs {
		rec := e.call(op, "POST", "/api/v1/channels", in)
		assertNoSecrets(t, "create response", rec.Body, secrets)
		c := into[channelBody](t, rec, 201)
		byName[c.Name] = c
	}
	if got := byName["feishu"].Config; got["webhook"] != "https://open.feishu.cn/open-apis/bot/v2/hook/********" || got["secret"] != notify.Mask {
		t.Errorf("feishu config: %+v", got)
	}
	if got := byName["telegram"].Config; got["bot_token"] != notify.Mask || got["chat_id"] != "42" {
		t.Errorf("telegram config: %+v", got)
	}
	if got := byName["ntfy"].Config; got["server"] != "https://********@ntfy.example.com" || got["token"] != notify.Mask || got["topic"] != "alerts" {
		t.Errorf("ntfy config: %+v", got)
	}
	if got := byName["email"].Config; got["password"] != notify.Mask || got["host"] != "smtp.example.com" || got["username"] != "mailer" {
		t.Errorf("email config: %+v", got)
	}

	rec := e.call(op, "GET", "/api/v1/channels", nil)
	assertNoSecrets(t, "channel list", rec.Body, secrets)
	if list := into[listJSON[channelBody]](t, rec, 200); len(list.Items) != len(inputs) {
		t.Fatalf("list has %d channels, want %d", len(list.Items), len(inputs))
	}
	// Updating with the masked config keeps the secrets and still shows none.
	for _, c := range byName {
		rec := e.call(op, "PUT", fmt.Sprintf("/api/v1/channels/%d", c.ID), map[string]any{"name": c.Name, "config": c.Config})
		assertNoSecrets(t, "update response", rec.Body, secrets)
		into[channelBody](t, rec, 200)
	}
	if _, m := e.storedConfig(byName["ntfy"].ID); m["server"] != "https://ntfyuser:ntfypass@ntfy.example.com" || m["token"] != "tk_ntfy_token" {
		t.Fatalf("ntfy secrets not kept: %+v", m)
	}
	if _, m := e.storedConfig(byName["email"].ID); m["password"] != "smtp-pass" {
		t.Fatalf("email password not kept: %+v", m)
	}

	var details string
	if err := e.st.Reader().QueryRow(`SELECT COALESCE(group_concat(detail, ' '), '') FROM audit_log`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	assertNoSecrets(t, "audit log", []byte(details), secrets)
}

func TestChannelUpdateCannotMoveAStoredSecret(t *testing.T) {
	e := newAPIEnv(t)
	op := auth.RoleOperator
	bark := into[channelBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{
		"name": "bark", "type": "bark", "config": map[string]any{"server": "https://bark.example.com", "key": "bark-device-key"}}), 201)
	mail := into[channelBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{
		"name": "mail", "type": "email", "config": map[string]any{
			"host": "smtp.example.com", "port": 587, "username": "mailer", "password": "smtp-pass",
			"from": "ovp@example.com", "to": []string{"ops@example.com"}}}), 201)

	cases := []struct {
		name string
		id   int64
		cfg  map[string]any
	}{
		{"bark server changed", bark.ID, map[string]any{"server": "https://evil.example.com", "key": notify.Mask}},
		{"bark server dropped", bark.ID, map[string]any{"key": notify.Mask}},
		{"email host changed", mail.ID, map[string]any{"host": "evil.example.com", "port": 587, "username": "mailer",
			"password": notify.Mask, "from": "ovp@example.com", "to": []string{"ops@example.com"}}},
		{"email port changed", mail.ID, map[string]any{"host": "smtp.example.com", "port": 2525, "username": "mailer",
			"password": notify.Mask, "from": "ovp@example.com", "to": []string{"ops@example.com"}}},
		{"email username changed", mail.ID, map[string]any{"host": "smtp.example.com", "port": 587, "username": "other",
			"password": notify.Mask, "from": "ovp@example.com", "to": []string{"ops@example.com"}}},
	}
	for _, c := range cases {
		before, _ := e.storedConfig(c.id)
		rec := e.call(op, "PUT", fmt.Sprintf("/api/v1/channels/%d", c.id), map[string]any{"name": "renamed", "config": c.cfg})
		if body := into[errorBody](t, rec, 400); body.Error.Code != "bad_request" {
			t.Errorf("%s: error code %q", c.name, body.Error.Code)
		}
		ch, err := e.st.GetChannel(t.Context(), c.id)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(ch.ConfigEnc, before) || ch.Name == "renamed" {
			t.Errorf("%s: the stored channel changed after a rejected update", c.name)
		}
	}

	// A new destination with the secret re-entered is fine, and the stored
	// config is exactly the validated one.
	into[channelBody](t, e.call(op, "PUT", fmt.Sprintf("/api/v1/channels/%d", bark.ID), map[string]any{
		"name": "bark", "config": map[string]any{"server": "https://bark2.example.com", "key": "new-device-key"}}), 200)
	if _, m := e.storedConfig(bark.ID); len(m) != 2 || m["server"] != "https://bark2.example.com" || m["key"] != "new-device-key" {
		t.Fatalf("stored bark config: %+v", m)
	}
	// Changing something other than the destination keeps the masked password.
	into[channelBody](t, e.call(op, "PUT", fmt.Sprintf("/api/v1/channels/%d", mail.ID), map[string]any{
		"name": "mail", "config": map[string]any{"host": "smtp.example.com", "port": 587, "username": "mailer",
			"password": notify.Mask, "from": "ovp@example.com", "to": []string{"oncall@example.com"}}}), 200)
	if _, m := e.storedConfig(mail.ID); m["password"] != "smtp-pass" || fmt.Sprint(m["to"]) != "[oncall@example.com]" {
		t.Fatalf("stored email config: %+v", m)
	}
}

func TestChannelRejectsMasksAndNonCanonicalKeys(t *testing.T) {
	e := newAPIEnv(t)
	op := auth.RoleOperator
	// email returns a valid email config with the given keys set, or removed when the value is nil.
	email := func(kv ...any) map[string]any {
		cfg := map[string]any{"host": "smtp.example.com", "port": 587, "username": "mailer", "password": "smtp-pass",
			"from": "ovp@example.com", "to": []string{"ops@example.com"}}
		for i := 0; i < len(kv); i += 2 {
			if kv[i+1] == nil {
				delete(cfg, kv[i].(string))
			} else {
				cfg[kv[i].(string)] = kv[i+1]
			}
		}
		return cfg
	}
	creates := map[string]map[string]any{
		"masked password":      {"name": "a", "type": "email", "config": email("password", notify.Mask)},
		"masked webhook":       {"name": "a", "type": "feishu", "config": map[string]any{"webhook": "https://open.feishu.cn/open-apis/bot/v2/hook/********"}},
		"partly masked secret": {"name": "a", "type": "webhook", "config": map[string]any{"url": "https://example.com/h", "secret": "abc" + notify.Mask}},
		"masked plain field":   {"name": "a", "type": "telegram", "config": map[string]any{"bot_token": "t", "chat_id": notify.Mask}},
		"PASSWORD":             {"name": "a", "type": "email", "config": email("password", nil, "PASSWORD", "smtp-pass")},
		"password twice":       {"name": "a", "type": "email", "config": email("Password", "other")},
		"Host":                 {"name": "a", "type": "email", "config": email("host", nil, "Host", "smtp.example.com")},
		"URL":                  {"name": "a", "type": "webhook", "config": map[string]any{"URL": "https://example.com/h"}},
		"Topic":                {"name": "a", "type": "ntfy", "config": map[string]any{"Topic": "alerts"}},
		"null config":          {"name": "a", "type": "webhook", "config": nil},
		"min_severity case":    {"name": "a", "type": "webhook", "config": map[string]any{"url": "https://example.com/h"}, "min_severity": "Critical"},
	}
	for name, body := range creates {
		if rec := e.call(op, "POST", "/api/v1/channels", body); rec.Status != 400 {
			t.Errorf("create with %s: status %d, want 400; body: %s", name, rec.Status, rec.Body)
		}
	}

	mail := into[channelBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{"name": "mail", "type": "email", "config": email()}), 201)
	path := fmt.Sprintf("/api/v1/channels/%d", mail.ID)
	before, _ := e.storedConfig(mail.ID)
	updates := map[string]map[string]any{
		"PASSWORD":         email("password", nil, "PASSWORD", notify.Mask),
		"Host":             email("password", notify.Mask, "host", nil, "Host", "smtp.example.com"),
		"username dropped": email("password", notify.Mask, "username", nil),
	}
	for name, cfg := range updates {
		if rec := e.call(op, "PUT", path, map[string]any{"name": "mail", "config": cfg}); rec.Status != 400 {
			t.Errorf("update with %s: status %d, want 400; body: %s", name, rec.Status, rec.Body)
		}
	}
	if rec := e.call(op, "PUT", path, map[string]any{"name": "mail", "config": email(), "min_severity": "fatal"}); rec.Status != 400 {
		t.Errorf("update with an unknown min_severity: status %d, want 400", rec.Status)
	}
	if after, _ := e.storedConfig(mail.ID); !bytes.Equal(before, after) {
		t.Fatal("a rejected update changed the stored config")
	}
}

func TestChannelNameConflicts(t *testing.T) {
	e := newAPIEnv(t)
	op := auth.RoleOperator
	cfg := map[string]any{"url": "https://example.com/h"}
	into[channelBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{"name": "ops", "type": "webhook", "config": cfg}), 201)
	other := into[channelBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{"name": "dev", "type": "webhook", "config": cfg}), 201)

	for name, rec := range map[string]*hubtest.Response{
		"create": e.call(op, "POST", "/api/v1/channels", map[string]any{"name": " ops ", "type": "webhook", "config": cfg}),
		"rename": e.call(op, "PUT", fmt.Sprintf("/api/v1/channels/%d", other.ID), map[string]any{"name": "ops", "config": cfg}),
	} {
		if body := into[errorBody](t, rec, 409); body.Error.Code != "conflict" {
			t.Errorf("%s: error code %q, want conflict", name, body.Error.Code)
		}
	}
}

func TestChannelTestErrorHidesTheAddress(t *testing.T) {
	e := newAPIEnv(t)
	op := auth.RoleOperator
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom "+r.URL.String(), http.StatusInternalServerError)
	}))
	t.Cleanup(failing.Close)
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()

	secrets := []string{"path-token-xyz", "query-token-xyz", "hookpass", "whsec-xyz", "/hooks/"}
	for i, base := range []string{failing.URL, closed.URL} {
		hookURL := strings.Replace(base, "http://", "http://hookuser:hookpass@", 1) + "/hooks/path-token-xyz?token=query-token-xyz"
		c := into[channelBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{
			"name": fmt.Sprintf("hook %d", i), "type": "webhook", "config": map[string]any{"url": hookURL, "secret": "whsec-xyz"}}), 201)

		rec := e.call(op, "POST", fmt.Sprintf("/api/v1/channels/%d/test", c.ID), nil)
		result := into[channelTestJSON](t, rec, 200)
		if result.OK || result.Error == "" {
			t.Fatalf("test of %s: %+v", base, result)
		}
		assertNoSecrets(t, "test result", rec.Body, append(secrets, hookURL))
	}
}

func TestBoundTestError(t *testing.T) {
	if got := boundTestError("short"); got != "short" {
		t.Fatalf("short message changed: %q", got)
	}
	for _, s := range []string{strings.Repeat("x", 1000), strings.Repeat("é", 400), "a" + strings.Repeat("界", 200)} {
		got := boundTestError(s)
		if len(got) > maxTestErrorBytes || !utf8.ValidString(got) || !strings.HasPrefix(s, strings.TrimSuffix(got, "...")) {
			t.Errorf("boundTestError(%d bytes) = %d bytes %q", len(s), len(got), got)
		}
	}
	if got := boundTestError(""); got != "send failed" {
		t.Errorf("empty message: %q, want \"send failed\"", got)
	}
	if got := boundTestError("bad \xff\xfe bytes"); !utf8.ValidString(got) || got != "bad "+string(utf8.RuneError)+" bytes" {
		t.Errorf("invalid UTF-8: %q", got)
	}
	if got := boundTestError(strings.Repeat("\xff", 1000)); len(got) > maxTestErrorBytes || !utf8.ValidString(got) {
		t.Errorf("long invalid UTF-8: %d bytes %q", len(got), got)
	}
}

func TestChannelTestIsThrottled(t *testing.T) {
	e := newAPIEnv(t)
	hook := newHookServer(t)
	op := auth.RoleOperator
	create := func(name string) string {
		c := into[channelBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{
			"name": name, "type": "webhook", "config": map[string]any{"url": hook.URL}}), 201)
		return fmt.Sprintf("/api/v1/channels/%d/test", c.ID)
	}
	first, second := create("first"), create("second")

	into[channelTestJSON](t, e.call(op, "POST", first, nil), 200)
	e.clk.Advance(minTestInterval - time.Millisecond)
	if body := into[errorBody](t, e.call(op, "POST", first, nil), 429); body.Error.Code != "rate_limited" {
		t.Fatalf("error code %q, want rate_limited", body.Error.Code)
	}
	// The limit is per channel.
	into[channelTestJSON](t, e.call(op, "POST", second, nil), 200)
	if got := len(hook.take()); got != 2 {
		t.Fatalf("%d requests sent, want 2 (the throttled test sends nothing)", got)
	}

	e.clk.Advance(time.Millisecond)
	if result := into[channelTestJSON](t, e.call(op, "POST", first, nil), 200); !result.OK {
		t.Fatalf("test after the interval: %+v", result)
	}
	if got := len(hook.take()); got != 1 {
		t.Fatalf("%d requests sent, want 1", got)
	}
	if n := e.auditCount("channel.test"); n != 3 {
		t.Fatalf("%d channel.test audit entries, want 3 (throttled tests are not audited)", n)
	}
}

func TestChannelTestOneAtATime(t *testing.T) {
	e := newAPIEnv(t)
	op := auth.RoleOperator
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(slow.Close)
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock) // runs before slow.Close

	c := into[channelBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{
		"name": "slow", "type": "webhook", "config": map[string]any{"url": slow.URL}}), 201)
	path := fmt.Sprintf("/api/v1/channels/%d/test", c.ID)

	done := make(chan *hubtest.Response, 1)
	go func() { done <- e.h.DoRaw(op, "POST", path, nil) }()
	recv(t, started)
	// The interval has passed, but the first test is still running.
	e.clk.Advance(minTestInterval)
	if body := into[errorBody](t, e.call(op, "POST", path, nil), 429); body.Error.Code != "rate_limited" {
		t.Fatalf("error code %q, want rate_limited", body.Error.Code)
	}
	unblock()
	if rec := recv(t, done); rec.Status != 200 {
		t.Fatalf("first test: status %d; body: %s", rec.Status, rec.Body)
	}
	if result := into[channelTestJSON](t, e.call(op, "POST", path, nil), 200); !result.OK {
		t.Fatalf("test after the first finished: %+v", result)
	}
	if got := len(started); got != 1 {
		t.Fatalf("%d requests reached the server after the first, want 1", got)
	}
}

// lastAuditDetail decodes the detail of the newest audit entry for action.
func (e *apiEnv) lastAuditDetail(action string) map[string]any {
	e.t.Helper()
	var raw string
	err := e.st.Reader().QueryRow(`SELECT detail FROM audit_log WHERE action=? ORDER BY id DESC LIMIT 1`, action).Scan(&raw)
	if err != nil {
		e.t.Fatalf("audit %s: %v", action, err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		e.t.Fatalf("audit %s detail %q: %v", action, raw, err)
	}
	return m
}

func TestDeleteAuditsRecordWhatWasDeleted(t *testing.T) {
	e := newAPIEnv(t)
	op := auth.RoleOperator
	dev := e.device("web-1", "edge")

	c := into[channelBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{
		"name": "ops hook", "type": "webhook", "config": map[string]any{"url": "https://example.com/h?token=abc"}}), 201)
	path := fmt.Sprintf("/api/v1/channels/%d", c.ID)
	if rec := e.call(op, "DELETE", path, nil); rec.Status != 204 {
		t.Fatalf("delete channel: %d %s", rec.Status, rec.Body)
	}
	if got := e.lastAuditDetail("channel.delete"); len(got) != 2 || got["name"] != "ops hook" || got["type"] != "webhook" {
		t.Fatalf("channel.delete detail: %+v", got)
	}

	sl := into[silenceJSON](t, e.call(op, "POST", "/api/v1/silences", map[string]any{
		"scope_type": "device", "scope_value": fmt.Sprint(dev), "ends_at": e.clk.Now().UnixMilli() + time.Hour.Milliseconds()}), 201)
	spath := fmt.Sprintf("/api/v1/silences/%d", sl.ID)
	if rec := e.call(op, "DELETE", spath, nil); rec.Status != 204 {
		t.Fatalf("delete silence: %d %s", rec.Status, rec.Body)
	}
	if got := e.lastAuditDetail("silence.delete"); len(got) != 2 || got["scope_type"] != "device" || got["scope_value"] != fmt.Sprint(dev) {
		t.Fatalf("silence.delete detail: %+v", got)
	}

	// Missing rows are still a 404 and leave no audit entry.
	into[errorBody](t, e.call(op, "DELETE", path, nil), 404)
	into[errorBody](t, e.call(op, "DELETE", spath, nil), 404)
	if e.auditCount("channel.delete") != 1 || e.auditCount("silence.delete") != 1 {
		t.Fatalf("audit counts: channel.delete %d, silence.delete %d", e.auditCount("channel.delete"), e.auditCount("silence.delete"))
	}
}

func TestChannelTypeCannotChange(t *testing.T) {
	e := newAPIEnv(t)
	op := auth.RoleOperator
	plain := map[string]any{"webhook": "https://open.feishu.cn/open-apis/bot/v2/hook/tok-123", "secret": "sec-123"}
	c := into[channelBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{"name": "f", "type": "feishu", "config": plain}), 201)
	path := fmt.Sprintf("/api/v1/channels/%d", c.ID)

	// Both configs would pass dingtalk's Validate: the type check alone rejects them.
	before, _ := e.storedConfig(c.ID)
	for name, cfg := range map[string]map[string]any{"masked": c.Config, "plain": plain} {
		rec := e.call(op, "PUT", path, map[string]any{"name": "f", "type": "dingtalk", "config": cfg})
		if body := into[errorBody](t, rec, 400); body.Error.Code != "bad_request" {
			t.Errorf("%s config: error code %q", name, body.Error.Code)
		}
		if after, _ := e.storedConfig(c.ID); !bytes.Equal(before, after) {
			t.Fatalf("%s config: a rejected type change altered the stored config", name)
		}
	}
	if ch, err := e.st.GetChannel(t.Context(), c.ID); err != nil || ch.Type != "feishu" {
		t.Fatalf("type after rejected changes: %+v, %v", ch, err)
	}

	// The current type may be given explicitly.
	updated := into[channelBody](t, e.call(op, "PUT", path, map[string]any{"name": "f", "type": "feishu", "config": c.Config}), 200)
	if updated.Type != "feishu" {
		t.Fatalf("updated type %q", updated.Type)
	}
	if _, m := e.storedConfig(c.ID); m["webhook"] != plain["webhook"] || m["secret"] != plain["secret"] {
		t.Fatalf("stored config after a same-type update: %+v", m)
	}

	// config is required on update too.
	before, _ = e.storedConfig(c.ID)
	into[errorBody](t, e.call(op, "PUT", path, map[string]any{"name": "f"}), 400)
	if after, _ := e.storedConfig(c.ID); !bytes.Equal(before, after) {
		t.Fatal("an update without config altered the stored config")
	}
}
