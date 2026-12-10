package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	testOrigin   = "http://hub.test"
	testPassword = "correct-horse-battery"
	// testRoutePrefix marks routes that tests register themselves; they are not in openapi.yaml.
	testRoutePrefix = "/api/v1/test/"
)

// ---------- OpenAPI contract checking ----------

var (
	specOnce sync.Once
	specDoc  *openapi3.T
	specErr  error

	coveredMu   sync.Mutex
	covered     = map[string]bool{} // route pattern -> a 2xx response was validated
	knownRoutes = map[string]bool{} // every API route any test server registered
)

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	specOnce.Do(func() {
		specDoc, specErr = openapi3.NewLoader().LoadFromFile(filepath.Join("..", "..", "proto", "openapi.yaml"))
		if specErr == nil {
			specErr = specDoc.Validate(context.Background())
		}
	})
	if specErr != nil {
		t.Fatalf("proto/openapi.yaml: %v", specErr)
	}
	return specDoc
}

// operationFor finds the OpenAPI operation of a mux pattern such as "GET /api/v1/devices/{id}".
func operationFor(doc *openapi3.T, pattern string) (*openapi3.PathItem, *openapi3.Operation, string, string) {
	method, path, _ := strings.Cut(pattern, " ")
	item := doc.Paths.Value(path)
	if item == nil {
		return nil, nil, method, path
	}
	return item, item.GetOperation(method), method, path
}

// checkContract validates a recorded response against openapi.yaml. Every
// request sent through env.send passes through here, so each handler test is
// also a contract test.
func checkContract(t *testing.T, pattern string, req *http.Request, status int, header http.Header, body []byte) {
	t.Helper()
	doc := loadSpec(t)
	item, op, method, path := operationFor(doc, pattern)
	if op == nil {
		t.Errorf("contract: %s is not described in proto/openapi.yaml", pattern)
		return
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: req,
			Route:   &routers.Route{Spec: doc, Path: path, PathItem: item, Method: method, Operation: op},
		},
		Status:  status,
		Header:  header,
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	in.SetBodyBytes(body)
	if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil {
		t.Errorf("contract: %s answered %d with a body that violates openapi.yaml: %v\nbody: %s", pattern, status, err, body)
		return
	}
	if status >= 200 && status < 300 {
		coveredMu.Lock()
		covered[pattern] = true
		coveredMu.Unlock()
	}
}

// ---------- fakes ----------

// fakeIngest stands in for *ingest.Hub and records what the handlers ask of it.
type fakeIngest struct {
	mu           sync.Mutex
	online       map[int64]bool
	pushed       []int64
	refreshed    []int64
	disconnected []string // "<device>:<code>"
}

func (f *fakeIngest) Online(id int64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.online[id]
}

func (f *fakeIngest) PushConfig(id int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushed = append(f.pushed, id)
}

func (f *fakeIngest) RefreshHardware(id int64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refreshed = append(f.refreshed, id)
	return f.online[id]
}

func (f *fakeIngest) Disconnect(id int64, code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disconnected = append(f.disconnected, fmt.Sprintf("%d:%d", id, code))
}

func (f *fakeIngest) setOnline(id int64, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.online[id] = on
}

// ---------- environment ----------

type env struct {
	srv *Server
	h   http.Handler
	st  *store.Store
	clk *clock.Fake
	bus *stream.Bus
	ing *fakeIngest
	cfg *config.Config
	dir string
	seq int
}

// actor is a user the tests send requests as: a cookie session or an API token.
type actor struct {
	id     int64
	name   string
	cookie string
	token  string
}

// newBareEnv builds a server on an empty database (no users: setup is still required).
func newBareEnv(t *testing.T, tweak ...func(*config.Config)) *env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	box, err := secret.Open(dir, "")
	if err != nil {
		t.Fatalf("open secret box: %v", err)
	}
	// The only config fields hub/api reads; see cfg.go.
	cfg := &config.Config{}
	cfg.DataDir = dir
	cfg.Backup.Keep = 7
	cfg.Update.Check = true
	for _, f := range tweak {
		f(cfg)
	}
	bus := stream.NewBus()
	hub := ingest.New(ingest.Options{Store: st, Clock: clk, ReportInterval: 30 * time.Second, HubVersion: "test"})
	srv := New(Deps{Store: st, Ingest: hub, Bus: bus, Secret: box, Clock: clk, Config: cfg})
	srv.auth.HashCost = 1000 // keep PBKDF2 cheap in tests
	fake := &fakeIngest{online: map[int64]bool{}}
	srv.ing = fake
	coveredMu.Lock()
	for _, rt := range srv.Routes() {
		knownRoutes[rt.Pattern] = true
	}
	coveredMu.Unlock()
	return &env{srv: srv, h: srv.Handler(), st: st, clk: clk, bus: bus, ing: fake, cfg: cfg, dir: dir}
}

// newEnv is newBareEnv plus one administrator, so the setup gate is open.
func newEnv(t *testing.T, tweak ...func(*config.Config)) *env {
	t.Helper()
	e := newBareEnv(t, tweak...)
	e.addUser(t, "root", auth.RoleAdmin)
	return e
}

// addUser inserts a user with testPassword and returns the id.
func (e *env) addUser(t *testing.T, name string, role auth.Role) int64 {
	t.Helper()
	hash, err := e.srv.auth.Hash(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	id, err := e.st.CreateUser(context.Background(), name, hash, string(role), false, e.clk.Now().UnixMilli())
	if err != nil {
		t.Fatalf("create user %s: %v", name, err)
	}
	return id
}

// actor creates a fresh user with the role and a cookie session for it.
func (e *env) actor(t *testing.T, role auth.Role) *actor {
	t.Helper()
	e.seq++
	name := fmt.Sprintf("%s%d", role, e.seq)
	id := e.addUser(t, name, role)
	sid, _, err := e.srv.auth.CreateSession(context.Background(), id, "192.0.2.1", "test")
	if err != nil {
		t.Fatal(err)
	}
	return &actor{id: id, name: name, cookie: sid}
}

// tokenActor creates a fresh user with the role and an API token of the scope.
func (e *env) tokenActor(t *testing.T, role auth.Role, scope string) *actor {
	t.Helper()
	a := e.actor(t, role)
	plain, _, err := e.srv.auth.CreateAPIToken(context.Background(), a.id, "test", scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &actor{id: a.id, name: a.name, token: plain}
}

// newReq builds a request the way the web panel would send it: JSON body,
// and for state-changing methods the Content-Type and Origin headers the
// CSRF rule asks for. a may be nil for an anonymous request.
func (e *env) newReq(t *testing.T, a *actor, method, path string, body any) *http.Request {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, testOrigin+path, rd)
	req.RemoteAddr = "192.0.2.1:40000"
	if isMutating(method) {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", testOrigin)
	}
	if a != nil && a.cookie != "" {
		req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: a.cookie})
	}
	if a != nil && a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	return req
}

// send runs the request through the full handler chain and checks the
// response against openapi.yaml.
func (e *env) send(t *testing.T, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	_, pattern := e.srv.mux.Handler(req)
	if e.isAPIRoute(pattern) {
		checkContract(t, pattern, req, rec.Code, rec.Header(), rec.Body.Bytes())
	}
	return rec
}

// isAPIRoute reports whether pattern was registered through Handle or
// handlePublic and is not one of the tests' own routes.
func (e *env) isAPIRoute(pattern string) bool {
	_, path, _ := strings.Cut(pattern, " ")
	if strings.HasPrefix(path, testRoutePrefix) {
		return false
	}
	for _, rt := range e.srv.Routes() {
		if rt.Pattern == pattern {
			return true
		}
	}
	return false
}

// do is newReq followed by send.
func (e *env) do(t *testing.T, a *actor, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return e.send(t, e.newReq(t, a, method, path, body))
}

// ---------- assertions ----------

func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d; want %d\nbody: %s", rec.Code, status, rec.Body.String())
	}
}

func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("status %d with a non-JSON error body: %s", rec.Code, rec.Body.String())
	}
	if rec.Code != status || body.Error.Code != code {
		t.Fatalf("got %d %q; want %d %q\nbody: %s", rec.Code, body.Error.Code, status, code, rec.Body.String())
	}
	if body.Error.Message == "" {
		t.Fatalf("error %q has an empty message", code)
	}
}

// decode unmarshals a response body into T, failing on unknown fields so
// that a test notices fields it does not know about.
func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	dec := json.NewDecoder(bytes.NewReader(rec.Body.Bytes()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode %T: %v\nbody: %s", v, err, rec.Body.String())
	}
	return v
}

// lastAudit returns the newest audit entry.
func (e *env) lastAudit(t *testing.T) store.AuditEntry {
	t.Helper()
	entries, err := e.st.ListAudit(context.Background(), 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("the audit log is empty")
	}
	return entries[0]
}

// wantAudit checks the newest audit entry.
func (e *env) wantAudit(t *testing.T, action, target, username string) {
	t.Helper()
	got := e.lastAudit(t)
	if got.Action != action || got.Target != target || got.Username != username {
		t.Fatalf("last audit entry = %s %s by %q; want %s %s by %q (detail %s)",
			got.Action, got.Target, got.Username, action, target, username, got.Detail)
	}
}

func (e *env) auditCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.st.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// sessionCookie returns the ovp_session cookie set by a response, or nil.
func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie {
			return c
		}
	}
	return nil
}
