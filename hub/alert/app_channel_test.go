package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// newAppAPIEnv is the channel routes with a dispatcher that has the app
// channel, as ovp-hub wires it: added to that dispatcher with Use, never
// registered globally (preflight C1).
func newAppAPIEnv(t *testing.T, defaultRelay string) *hubtest.Env {
	t.Helper()
	h := hubtest.New(t)
	disp := notify.NewDispatcher(h.Store, h.Secret, h.Clock)
	t.Cleanup(disp.Close)
	disp.Use(notify.NewAppChannel(h.Store, defaultRelay))
	NewEngine(h.Store, h.Ingest, disp, h.Bus, h.Clock, "").RegisterRoutes(h.Server)
	return h
}

func postApp(h *hubtest.Env, role auth.Role, config string) *hubtest.Response {
	return h.Do(role, "POST", "/api/v1/channels", map[string]any{
		"name": "phones", "type": "app", "config": json.RawMessage(config),
	})
}

func putApp(h *hubtest.Env, role auth.Role, id int64, config string) *hubtest.Response {
	return h.Do(role, "PUT", "/api/v1/channels/"+strconv.FormatInt(id, 10), map[string]any{
		"name": "phones", "type": "app", "config": json.RawMessage(config),
	})
}

type appChannelBody struct {
	ID     int64 `json:"id"`
	Config struct {
		UserIDs []int64 `json:"user_ids"`
		Relay   string  `json:"relay"`
	} `json:"config"`
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func appBody(r *hubtest.Response) appChannelBody {
	var b appChannelBody
	r.JSON(&b)
	return b
}

func (b appChannelBody) storedRelay(t *testing.T, h *hubtest.Env) string {
	t.Helper()
	r := h.Do(auth.RoleAdmin, "GET", "/api/v1/channels", nil)
	var list struct {
		Items []appChannelBody `json:"items"`
	}
	r.JSON(&list)
	for _, c := range list.Items {
		if c.ID == b.ID {
			return c.Config.Relay
		}
	}
	t.Fatalf("channel %d not listed: %s", b.ID, r.Body)
	return ""
}

func TestAppChannelNeedsARelay(t *testing.T) {
	h := newAppAPIEnv(t, "")
	r := postApp(h, auth.RoleAdmin, `{"user_ids":[]}`)
	if b := appBody(r); r.Status != http.StatusBadRequest || b.Error.Code != "bad_request" ||
		!strings.HasPrefix(b.Error.Message, "push relay is not configured") {
		t.Fatalf("app channel without a relay: %d %s", r.Status, r.Body)
	}
	if r := postApp(h, auth.RoleAdmin, `{"user_ids":[],"relay":"https://relay.example.com"}`); r.Status != http.StatusCreated {
		t.Fatalf("app channel with a relay: %d %s", r.Status, r.Body)
	}
	if r := postApp(h, auth.RoleAdmin, `{"relay":"https://u:p@relay.example.com"}`); r.Status != http.StatusBadRequest {
		t.Fatalf("relay with credentials: %d %s", r.Status, r.Body)
	}
}

func TestAppChannelWithTheBuiltInRelay(t *testing.T) {
	h := newAppAPIEnv(t, "https://relay.example.com")
	// Not naming a relay is open to operators.
	if r := postApp(h, auth.RoleOperator, `{}`); r.Status != http.StatusCreated {
		t.Fatalf("app channel using the built-in relay: %d %s", r.Status, r.Body)
	}
}

// Only an administrator may set or change relay (P4-d, preflight C3): an
// operator could otherwise collect every phone's push token on a server of
// their own. A non-admin may send relay back exactly as stored, which the
// panel does when an operator edits other fields.
func TestOnlyAdminsSetTheRelay(t *testing.T) {
	h := newAppAPIEnv(t, "https://builtin.example.com")
	const relay = "https://relay.example.com/base"

	// An operator creates with a relay: 403, nothing stored or audited.
	r := postApp(h, auth.RoleOperator, `{"relay":"`+relay+`"}`)
	if b := appBody(r); r.Status != http.StatusForbidden || b.Error.Code != "forbidden" {
		t.Fatalf("operator created with a relay: %d %s", r.Status, r.Body)
	}
	var n int
	if err := h.Store.Reader().QueryRow(`SELECT COUNT(*) FROM channels`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("channels after the refused create: %d, %v", n, err)
	}

	// The admin creates it; the relay is shown unmasked.
	r = postApp(h, auth.RoleAdmin, `{"user_ids":[],"relay":"`+relay+`"}`)
	ch := appBody(r)
	if r.Status != http.StatusCreated || ch.Config.Relay != relay {
		t.Fatalf("admin create: %d %s", r.Status, r.Body)
	}
	uid := h.UserID(auth.RoleViewer)

	// An operator edits user_ids and sends the same relay back: 200.
	r = putApp(h, auth.RoleOperator, ch.ID, `{"user_ids":[`+strconv.FormatInt(uid, 10)+`],"relay":"`+relay+`"}`)
	if b := appBody(r); r.Status != http.StatusOK || len(b.Config.UserIDs) != 1 || b.Config.Relay != relay {
		t.Fatalf("operator edit with the stored relay: %d %s", r.Status, r.Body)
	}

	// An operator changes the relay, even only its spelling, or clears it: 403.
	for _, cfg := range []string{
		`{"relay":"https://evil.example.com"}`,
		`{"relay":"` + relay + `/"}`,
		`{"relay":""}`,
		`{"user_ids":[]}`,
	} {
		if r := putApp(h, auth.RoleOperator, ch.ID, cfg); r.Status != http.StatusForbidden || appBody(r).Error.Code != "forbidden" {
			t.Fatalf("operator PUT %s: %d %s", cfg, r.Status, r.Body)
		}
	}
	if got := ch.storedRelay(t, h); got != relay {
		t.Fatalf("stored relay = %q after refused edits", got)
	}

	// The admin may change it.
	if r := putApp(h, auth.RoleAdmin, ch.ID, `{"relay":"https://relay2.example.com"}`); r.Status != http.StatusOK {
		t.Fatalf("admin PUT: %d %s", r.Status, r.Body)
	}

	// A channel on the built-in relay: an operator may keep relay empty
	// (200) but not point it somewhere (403).
	r = h.Do(auth.RoleOperator, "POST", "/api/v1/channels", map[string]any{
		"name": "builtin", "type": "app", "config": json.RawMessage(`{"relay":""}`)})
	builtin := appBody(r)
	if r.Status != http.StatusCreated {
		t.Fatalf("operator create on the built-in relay: %d %s", r.Status, r.Body)
	}
	if r := h.Do(auth.RoleOperator, "PUT", "/api/v1/channels/"+strconv.FormatInt(builtin.ID, 10), map[string]any{
		"name": "builtin", "config": json.RawMessage(`{"user_ids":[1]}`)}); r.Status != http.StatusOK {
		t.Fatalf("operator edit on the built-in relay: %d %s", r.Status, r.Body)
	}
	if r := h.Do(auth.RoleOperator, "PUT", "/api/v1/channels/"+strconv.FormatInt(builtin.ID, 10), map[string]any{
		"name": "builtin", "config": json.RawMessage(`{"relay":"https://evil.example.com"}`)}); r.Status != http.StatusForbidden {
		t.Fatalf("operator set a relay on a built-in channel: %d %s", r.Status, r.Body)
	}

	// An operator cannot turn another channel into an app channel with a
	// relay: the type of a channel never changes.
	r = h.Do(auth.RoleOperator, "POST", "/api/v1/channels", map[string]any{
		"name": "hook", "type": "webhook", "config": json.RawMessage(`{"url":"https://hook.example.com/x"}`)})
	hook := appBody(r)
	if r.Status != http.StatusCreated {
		t.Fatalf("webhook: %d %s", r.Status, r.Body)
	}
	r = h.Do(auth.RoleOperator, "PUT", "/api/v1/channels/"+strconv.FormatInt(hook.ID, 10), map[string]any{
		"name": "hook", "type": "app", "config": json.RawMessage(`{"relay":"https://evil.example.com"}`)})
	if r.Status/100 == 2 {
		t.Fatalf("operator turned a webhook into an app channel: %d %s", r.Status, r.Body)
	}
	if c, err := h.Store.GetChannel(context.Background(), hook.ID); err != nil || c.Type != "webhook" {
		t.Fatalf("webhook channel after the refused type change: %+v, %v", c, err)
	}
}

// The routes list and check types through the engine's dispatcher, so a
// dispatcher without the app channel does not offer it.
func TestChannelTypesComeFromTheDispatcher(t *testing.T) {
	h := newAppAPIEnv(t, "")
	r := h.Do(auth.RoleAdmin, "POST", "/api/v1/channels", map[string]any{"name": "x", "type": "nope", "config": json.RawMessage(`{}`)})
	if b := appBody(r); r.Status != http.StatusBadRequest || !strings.Contains(b.Error.Message, "app") {
		t.Fatalf("unknown type with the app channel: %d %s", r.Status, r.Body)
	}
	plain := newAPIEnv(t)
	r = plain.call(auth.RoleAdmin, "POST", "/api/v1/channels", map[string]any{
		"name": "x", "type": "app", "config": json.RawMessage(`{"relay":"https://relay.example.com"}`)})
	if b := appBody(r); r.Status != http.StatusBadRequest || !strings.HasPrefix(b.Error.Message, "type must be one of") ||
		strings.Contains(b.Error.Message, "app") {
		t.Fatalf("app type without the app channel: %d %s", r.Status, r.Body)
	}
}

// A test send goes through the dispatcher's own app channel to the relay.
func TestAppChannelTestMessageReachesThePhone(t *testing.T) {
	var mu sync.Mutex
	var got []map[string]any
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []map[string]any `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		got = append(got, req.Messages...)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"ok":true}]}`))
	}))
	defer relay.Close()

	h := newAppAPIEnv(t, "")
	ctx := context.Background()
	phone, err := h.Store.CreateMobileDevice(ctx, h.UserID(auth.RoleViewer), "Pixel", "android", "0.6.0", "h1", "w1", hubtest.StartMS)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Store.SetMobilePush(ctx, phone, store.MobilePush{Provider: "fcm", Token: "fcm-token", MinSeverity: "critical", Privacy: "full"}); err != nil {
		t.Fatal(err)
	}
	r := postApp(h, auth.RoleAdmin, `{"user_ids":[],"relay":"`+relay.URL+`"}`)
	if r.Status != http.StatusCreated {
		t.Fatalf("create: %d %s", r.Status, r.Body)
	}
	var res struct {
		OK bool `json:"ok"`
	}
	h.Do(auth.RoleOperator, "POST", "/api/v1/channels/"+strconv.FormatInt(appBody(r).ID, 10)+"/test", nil).JSON(&res)
	mu.Lock()
	defer mu.Unlock()
	if !res.OK || len(got) != 1 || got[0]["token"] != "fcm-token" || got[0]["title"] != "[TEST] Test notification" {
		t.Fatalf("test send ok=%v, relay received %v", res.OK, got)
	}
}
