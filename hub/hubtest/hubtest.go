// Package hubtest is the shared harness for route tests. It is a normal
// (non-test) package so that the tests of any hub package can import it, but
// nothing outside of _test.go files may do so: it pulls in kin-openapi, which
// must never be linked into ovp-hub or ovp-agent.
//
// An Env is a complete API server on a temporary database with a fake clock
// and one user plus one API token per role. Do sends a request as a role and
// checks the response against proto/openapi.yaml; DoRaw skips the check;
// DoRequest checks a request the test built itself.
package hubtest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	// Anonymous sends a request without credentials.
	Anonymous auth.Role = ""
	// ReadOnly sends a request with the read-scope API token. The token
	// belongs to the admin user, so only the scope restricts it.
	ReadOnly auth.Role = "readonly"

	// Password is the password of every user New creates.
	Password = "correct-horse-battery"
	// Origin is the scheme and host requests are addressed to.
	Origin = "http://hub.test"
	// RemoteAddr is the client address of every request.
	RemoteAddr = "192.0.2.1:40000"
	// StartMS is where the fake clock starts (Unix milliseconds).
	StartMS int64 = 1_790_000_000_000
)

// Env is one isolated hub: real store, secret box, bus and API server.
type Env struct {
	Server  *api.Server  // register more routes on it before sending requests to them
	Handler http.Handler // Server.Handler()
	Store   *store.Store
	Clock   *clock.Fake
	Bus     *stream.Bus
	Secret  *secret.Box
	Ingest  *ingest.Hub // a real hub with no agents connected: every device is offline
	Config  *config.Config
	Dir     string // the temporary data directory

	t      testing.TB
	users  map[auth.Role]int64
	tokens map[auth.Role]string
}

// Response is a recorded HTTP response.
type Response struct {
	Status int
	Header http.Header
	Body   []byte

	t testing.TB
}

// New builds an Env that is cleaned up when the test ends. The users are
// named "viewer", "operator" and "admin". Each tweak may change the
// configuration before the server is created.
func New(t testing.TB, tweak ...func(*config.Config)) *Env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewFake(time.UnixMilli(StartMS))
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clk)
	if err != nil {
		t.Fatalf("hubtest: open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	box, err := secret.Open(dir, "")
	if err != nil {
		t.Fatalf("hubtest: open secret box: %v", err)
	}
	cfg := &config.Config{}
	cfg.DataDir = dir
	cfg.Backup.Keep = 7
	cfg.Update.Check = true
	for _, f := range tweak {
		f(cfg)
	}
	bus := stream.NewBus()
	hub := ingest.New(ingest.Options{Store: st, Clock: clk, ReportInterval: 30 * time.Second, HubVersion: "test"})
	t.Cleanup(hub.Close)
	srv := api.New(api.Deps{Store: st, Ingest: hub, Bus: bus, Secret: box, Clock: clk, Config: cfg})
	srv.SetHashCost(1000) // cheap on purpose; production uses 600000
	t.Cleanup(srv.CloseStreams)

	e := &Env{
		Server: srv, Handler: srv.Handler(), Store: st, Clock: clk, Bus: bus, Secret: box, Ingest: hub,
		Config: cfg, Dir: dir,
		t: t, users: map[auth.Role]int64{}, tokens: map[auth.Role]string{},
	}
	hash, err := auth.HashPasswordCost(Password, 1000) // cheap on purpose; production uses 600000
	if err != nil {
		t.Fatalf("hubtest: hash password: %v", err)
	}
	// admin first: it gets id 1, like the administrator the setup wizard creates.
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleOperator, auth.RoleViewer} {
		id, err := st.CreateUser(ctx, string(role), hash, string(role), false, StartMS)
		if err != nil {
			t.Fatalf("hubtest: create user %s: %v", role, err)
		}
		e.users[role] = id
		e.tokens[role] = e.newToken(id, string(role), "write")
	}
	e.tokens[ReadOnly] = e.newToken(e.users[auth.RoleAdmin], "readonly", "read")
	return e
}

func (e *Env) newToken(userID int64, name, scope string) string {
	e.t.Helper()
	plain, hash := ingest.NewToken(ingest.PrefixAPI)
	if _, err := e.Store.CreateAPIToken(context.Background(), userID, name, hash, scope, nil, StartMS); err != nil {
		e.t.Fatalf("hubtest: create API token: %v", err)
	}
	return plain
}

// UserID returns the id of the user with the role (ReadOnly maps to admin).
func (e *Env) UserID(role auth.Role) int64 {
	if role == ReadOnly {
		role = auth.RoleAdmin
	}
	id, ok := e.users[role]
	if !ok {
		e.t.Fatalf("hubtest: no user for role %q", role)
	}
	return id
}

// Token returns the API token Do uses for the role: a write-scope token for
// viewer, operator and admin, the read-scope token for ReadOnly.
func (e *Env) Token(role auth.Role) string {
	tok, ok := e.tokens[role]
	if !ok {
		e.t.Fatalf("hubtest: no token for role %q", role)
	}
	return tok
}

// Do sends a request as the role and checks the response against
// proto/openapi.yaml: the path and method must be described there, the
// status must be listed for the operation and the body must match its
// schema. A violation fails the test (t.Errorf) and the response is still
// returned. body is marshalled to JSON unless it is nil, a []byte or a string.
func (e *Env) Do(role auth.Role, method, path string, body any) *Response {
	e.t.Helper()
	req, resp := e.roundTrip(role, method, path, body)
	if err := validate(req, resp); err != nil {
		e.t.Errorf("hubtest: %s %s answered %d: %v\nbody: %s", method, path, resp.Status, err, resp.Body)
	}
	return resp
}

// DoRequest serves a request the caller built and checks the response
// against proto/openapi.yaml like Do. It is for requests Do cannot make:
// with a cookie session, a phone token or other headers. The request is
// sent as it is: no role token is added, and RemoteAddr is what the caller
// set (httptest.NewRequest's default unless changed; Do uses RemoteAddr).
func (e *Env) DoRequest(req *http.Request) *Response {
	e.t.Helper()
	rec := httptest.NewRecorder()
	e.Handler.ServeHTTP(rec, req)
	resp := &Response{Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes(), t: e.t}
	if err := validate(req, resp); err != nil {
		e.t.Errorf("hubtest: %s %s answered %d: %v\nbody: %s", req.Method, req.URL.Path, resp.Status, err, resp.Body)
	}
	return resp
}

// DoRaw is Do without the OpenAPI check, for paths that are not part of the
// description (test routes, the web panel) and for event streams.
func (e *Env) DoRaw(role auth.Role, method, path string, body any) *Response {
	e.t.Helper()
	_, resp := e.roundTrip(role, method, path, body)
	return resp
}

func (e *Env) roundTrip(role auth.Role, method, path string, body any) (*http.Request, *Response) {
	e.t.Helper()
	var raw []byte
	switch b := body.(type) {
	case nil:
	case []byte:
		raw = b
	case string:
		raw = []byte(b)
	default:
		var err error
		if raw, err = json.Marshal(body); err != nil {
			e.t.Fatalf("hubtest: marshal request body: %v", err)
		}
	}
	req := httptest.NewRequest(method, Origin+path, bytes.NewReader(raw))
	req.RemoteAddr = RemoteAddr
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Content-Type", "application/json")
	}
	if role != Anonymous {
		req.Header.Set("Authorization", "Bearer "+e.Token(role))
	}
	rec := httptest.NewRecorder()
	e.Handler.ServeHTTP(rec, req)
	return req, &Response{Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes(), t: e.t}
}

// JSON unmarshals the body into v and fails the test if that is not possible.
func (r *Response) JSON(v any) {
	r.t.Helper()
	if err := json.Unmarshal(r.Body, v); err != nil {
		r.t.Fatalf("hubtest: decode response (status %d): %v\nbody: %s", r.Status, err, r.Body)
	}
}

// ErrorCode returns error.code of an error response, or "" if the body is
// not an error object.
func (r *Response) ErrorCode() string {
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(r.Body, &body) != nil {
		return ""
	}
	return body.Error.Code
}

// ---------- OpenAPI ----------

var (
	docOnce sync.Once
	doc     *openapi3.T
	docErr  error
)

// SpecPath returns the absolute path of proto/openapi.yaml, found relative
// to this source file so that it works from any package's test. When the
// binary was built with -trimpath the source path does not exist; SpecPath
// then walks up from the working directory to the directory holding go.mod.
func SpecPath() string {
	_, file, _, _ := runtime.Caller(0)
	p := filepath.Join(filepath.Dir(file), "..", "..", "proto", "openapi.yaml")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	if dir, err := os.Getwd(); err == nil {
		for {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				return filepath.Join(dir, "proto", "openapi.yaml")
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return p
}

func loadDoc() (*openapi3.T, error) {
	docOnce.Do(func() {
		doc, docErr = openapi3.NewLoader().LoadFromFile(SpecPath())
		if docErr == nil {
			docErr = doc.Validate(context.Background())
		}
	})
	return doc, docErr
}

// findPath returns the path template of the description that matches a
// request path. Literal segments win over {parameters}.
func findPath(d *openapi3.T, reqPath string) (string, *openapi3.PathItem) {
	want := strings.Split(reqPath, "/")
	best, bestLiteral := "", -1
	for tmpl := range d.Paths.Map() {
		parts := strings.Split(tmpl, "/")
		if len(parts) != len(want) {
			continue
		}
		literal, ok := 0, true
		for i, p := range parts {
			switch {
			case strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}"):
				ok = want[i] != ""
			case p == want[i]:
				literal++
			default:
				ok = false
			}
			if !ok {
				break
			}
		}
		if ok && (literal > bestLiteral || (literal == bestLiteral && tmpl < best)) {
			best, bestLiteral = tmpl, literal
		}
	}
	if best == "" {
		return "", nil
	}
	return best, d.Paths.Value(best)
}

func validate(req *http.Request, resp *Response) error {
	d, err := loadDoc()
	if err != nil {
		return fmt.Errorf("proto/openapi.yaml: %w", err)
	}
	return validateDoc(d, req, resp)
}

// validateDoc checks resp against the operation of d that matches req. The
// query string plays no part in finding the operation. A redirect (3xx) must
// be listed for the operation under its own status code (a default response
// does not count); only its status and declared headers are checked, never
// its body, because http.Redirect writes a short HTML page.
func validateDoc(d *openapi3.T, req *http.Request, resp *Response) error {
	tmpl, item := findPath(d, req.URL.Path)
	if item == nil {
		return fmt.Errorf("the path is not described in proto/openapi.yaml (use DoRaw for paths outside the description)")
	}
	op := item.GetOperation(req.Method)
	if op == nil {
		return fmt.Errorf("%s %s is not described in proto/openapi.yaml", req.Method, tmpl)
	}
	opts := &openapi3filter.Options{IncludeResponseStatus: true}
	if resp.Status >= 300 && resp.Status < 400 {
		if op.Responses.Status(resp.Status) == nil {
			return fmt.Errorf("status %d is not declared for %s %s in proto/openapi.yaml", resp.Status, req.Method, tmpl)
		}
		opts.ExcludeResponseBody = true
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: req,
			Route:   &routers.Route{Spec: d, Path: tmpl, PathItem: item, Method: req.Method, Operation: op},
		},
		Status:  resp.Status,
		Header:  resp.Header,
		Options: opts,
	}
	in.SetBodyBytes(resp.Body)
	if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil {
		return fmt.Errorf("the response violates proto/openapi.yaml (%s %s): %w", req.Method, tmpl, err)
	}
	return nil
}
