package mobile

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// testEnv is a hubtest.Env with the phone routes registered. hubtest.Do
// always authenticates with the role's API token, so the helpers below send
// requests with any bearer token or with a cookie session instead, through
// hubtest.DoRequest, which checks the responses against proto/openapi.yaml
// the same way Do does.
type testEnv struct {
	*hubtest.Env
	svc  *Service
	t    *testing.T
	disp *notify.Dispatcher
}

// addAppChannel stores an app channel with the given config, sealed as
// the channel routes would.
func (e *testEnv) addAppChannel(name, config string, enabled bool) int64 {
	e.t.Helper()
	enc, err := e.disp.SealConfig(json.RawMessage(config))
	if err != nil {
		e.t.Fatal(err)
	}
	id, err := e.Store.CreateChannel(context.Background(), &store.Channel{Name: name, Type: notify.AppType, ConfigEnc: enc, Enabled: enabled, MinSeverity: "info", CreatedAt: 1})
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

type envOpts struct {
	tweak     []func(*config.Config)
	online    OnlineChecker
	pushAvail func(context.Context, int64) (bool, error)
}

type envOption func(*envOpts)

func withConfig(f func(*config.Config)) envOption {
	return func(o *envOpts) { o.tweak = append(o.tweak, f) }
}

func withOnline(c OnlineChecker) envOption {
	return func(o *envOpts) { o.online = c }
}

// withPushAvailable replaces the dispatcher's per-user push check.
func withPushAvailable(f func(context.Context, int64) (bool, error)) envOption {
	return func(o *envOpts) { o.pushAvail = f }
}

func newTestEnv(t *testing.T, opts ...envOption) *testEnv {
	t.Helper()
	var o envOpts
	for _, f := range opts {
		f(&o)
	}
	e := hubtest.New(t, o.tweak...)
	var online OnlineChecker = e.Ingest
	if o.online != nil {
		online = o.online
	}
	// push_available comes from a dispatcher with the app channel, as
	// ovp-hub wires it.
	disp := notify.NewDispatcher(e.Store, e.Secret, e.Clock)
	t.Cleanup(disp.Close)
	disp.Use(notify.NewAppChannel(e.Store, ""))
	pushAvail := disp.PushAvailable
	if o.pushAvail != nil {
		pushAvail = o.pushAvail
	}
	svc := New(Options{Store: e.Store, Ingest: online, Clock: e.Clock, PublicURL: e.Config.PublicURL, PushAvailable: pushAvail})
	svc.RegisterRoutes(e.Server)
	return &testEnv{Env: e, svc: svc, t: t, disp: disp}
}

// resp is a hubtest.Response with a status assertion.
type resp struct {
	*hubtest.Response
	t *testing.T
}

func (r *resp) mustStatus(code int) *resp {
	r.t.Helper()
	if r.Status != code {
		r.t.Fatalf("status %d; want %d\nbody: %s", r.Status, code, r.Body)
	}
	return r
}

func (e *testEnv) send(method, path string, body any, bearer string, cookies []*http.Cookie) *resp {
	e.t.Helper()
	var raw []byte
	switch b := body.(type) {
	case nil:
	case string:
		raw = []byte(b)
	default:
		var err error
		if raw, err = json.Marshal(body); err != nil {
			e.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, hubtest.Origin+path, bytes.NewReader(raw))
	req.RemoteAddr = hubtest.RemoteAddr
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	if len(cookies) > 0 {
		req.Header.Set("Origin", hubtest.Origin)
	}
	return &resp{Response: e.DoRequest(req), t: e.t}
}

func (e *testEnv) anon(method, path string, body any) *resp {
	return e.send(method, path, body, "", nil)
}

func (e *testEnv) bearer(token, method, path string, body any) *resp {
	return e.send(method, path, body, token, nil)
}

func (e *testEnv) withCookie(c []*http.Cookie, method, path string, body any) *resp {
	return e.send(method, path, body, "", c)
}

// login signs the user in with hubtest.Password and returns the session cookie.
func (e *testEnv) login(username string) []*http.Cookie {
	e.t.Helper()
	r := e.anon("POST", "/api/v1/auth/login", map[string]string{"username": username, "password": hubtest.Password})
	r.mustStatus(http.StatusOK)
	cookies := (&http.Response{Header: r.Header}).Cookies()
	if len(cookies) == 0 {
		e.t.Fatal("login set no cookie")
	}
	return cookies
}

type session struct {
	Token       string `json:"token"`
	WidgetToken string `json:"widget_token"`
	DeviceID    int64  `json:"device_id"`
	User        struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
		Role     string `json:"role"`
	} `json:"user"`
	Hub struct {
		ID            string `json:"id"`
		Name          string `json:"name"`
		Version       string `json:"version"`
		PushAvailable bool   `json:"push_available"`
	} `json:"hub"`
}

type pairStart struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expires_at"`
	QR        string `json:"qr"`
	HubURL    string `json:"hub_url"`
}

// key is the k parameter of the QR text (P4-e).
func (p pairStart) key(t *testing.T) string {
	t.Helper()
	u, err := url.Parse(p.QR)
	if err != nil {
		t.Fatalf("QR text %q: %v", p.QR, err)
	}
	return u.Query().Get("k")
}

func (e *testEnv) startPairing(username string) pairStart {
	e.t.Helper()
	var out pairStart
	e.withCookie(e.login(username), "POST", "/api/v1/mobile/pair/start", map[string]any{}).mustStatus(http.StatusOK).JSON(&out)
	return out
}

// pair runs the whole QR flow (code and key) for the user and returns the
// phone's session. It moves the clock 6 s forward so that tests pairing
// many phones stay below the limit of 10 completions per minute.
func (e *testEnv) pair(username, name, platform string) session {
	e.t.Helper()
	start := e.startPairing(username)
	var s session
	e.anon("POST", "/api/v1/mobile/pair/complete", map[string]string{
		"code": start.Code, "key": start.key(e.t), "name": name, "platform": platform, "app_version": "0.6.0",
	}).mustStatus(http.StatusOK).JSON(&s)
	e.Clock.Advance(6 * time.Second)
	return s
}

func (e *testEnv) audit() []store.AuditEntry {
	e.t.Helper()
	entries, err := e.Store.ListAudit(context.Background(), 0, 200)
	if err != nil {
		e.t.Fatal(err)
	}
	return entries
}

// auditHas returns the newest entry with the action, or nil; it also fails
// the test when any entry mentions one of the secrets.
func (e *testEnv) auditHas(action string, secrets ...string) *store.AuditEntry {
	e.t.Helper()
	entries := e.audit()
	var found *store.AuditEntry
	for i, a := range entries {
		for _, s := range secrets {
			if s != "" && strings.Contains(a.Action+a.Target+a.Username+a.Detail, s) {
				e.t.Errorf("audit entry %+v contains a secret", a)
			}
		}
		if a.Action == action && found == nil {
			found = &entries[i]
		}
	}
	return found
}
