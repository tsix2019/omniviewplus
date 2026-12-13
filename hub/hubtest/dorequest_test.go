package hubtest

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/api"
)

// DoRequest serves a request the test built itself (here with a cookie
// session instead of a role's API token) and checks the response against
// proto/openapi.yaml like Do.
func TestDoRequestChecksTheDescription(t *testing.T) {
	spy := &spyTB{TB: t}
	e := New(spy)
	login := e.Do(Anonymous, "POST", "/api/v1/auth/login", map[string]string{"username": "viewer", "password": Password})
	cookies := (&http.Response{Header: login.Header}).Cookies()
	if login.Status != 200 || len(cookies) == 0 {
		t.Fatalf("login = %d, cookies %v", login.Status, cookies)
	}

	req := httptest.NewRequest("GET", Origin+"/api/v1/me", nil)
	req.RemoteAddr = RemoteAddr
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp := e.DoRequest(req)
	var me struct {
		User struct {
			Username string `json:"username"`
		} `json:"user"`
		ViaToken bool `json:"via_token"`
	}
	resp.JSON(&me)
	if resp.Status != 200 || me.User.Username != "viewer" || me.ViaToken || len(spy.errs) != 0 {
		t.Fatalf("GET /me with the cookie = %d %+v, errors %v", resp.Status, me, spy.errs)
	}

	e.Server.HandlePublic("GET /api/v1/test/ping", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, map[string]string{"pong": "ok"})
	})
	if resp := e.DoRequest(httptest.NewRequest("GET", Origin+"/api/v1/test/ping", nil)); resp.Status != 200 {
		t.Fatalf("DoRequest still returns the response; got %d", resp.Status)
	}
	if len(spy.errs) != 1 || !strings.Contains(spy.errs[0], "not described in proto/openapi.yaml") {
		t.Fatalf("undescribed path: errors = %v", spy.errs)
	}

	// The request is sent as built: no role token is added.
	spy.errs = nil
	if resp := e.DoRequest(httptest.NewRequest("GET", Origin+"/api/v1/me", nil)); resp.Status != 401 || resp.ErrorCode() != "unauthorized" || len(spy.errs) != 0 {
		t.Fatalf("bare request: %d %q, errors %v", resp.Status, resp.ErrorCode(), spy.errs)
	}
}
