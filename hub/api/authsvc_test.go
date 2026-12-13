package api_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestAuthIsTheServersOwnService(t *testing.T) {
	e := hubtest.New(t)
	a := e.Server.Auth()
	if a == nil || a != e.Server.Auth() {
		t.Fatal("Auth() must return the same non-nil service every time")
	}
	// Failures recorded through Auth() lock the web login too: one limiter.
	for i := 0; i < auth.LoginMaxFailures; i++ {
		if _, err := a.CheckLogin(context.Background(), "viewer", "wrong password", "", "192.0.2.1"); err == nil {
			t.Fatal("wrong password accepted")
		}
	}
	resp := e.Do(hubtest.Anonymous, "POST", "/api/v1/auth/login",
		map[string]string{"username": "viewer", "password": hubtest.Password})
	if resp.Status != http.StatusTooManyRequests || resp.ErrorCode() != "locked" {
		t.Fatalf("web login after %d failures through Auth(): %d %q", auth.LoginMaxFailures, resp.Status, resp.ErrorCode())
	}
}

func TestFireSecurityReachesTheReceiver(t *testing.T) {
	e := hubtest.New(t)
	var got []string
	e.Server.OnSecurity(func(title, body string) { got = append(got, title+"|"+body) })
	e.Server.FireSecurity("t", "b")
	if len(got) != 1 || got[0] != "t|b" {
		t.Fatalf("received %v", got)
	}
}

func TestWriteErrorMatchesHandle(t *testing.T) {
	e := hubtest.New(t)
	cases := map[string]struct {
		err    error
		status int
		code   string
	}{
		"/api/v1/test/teapot":   {api.Error(http.StatusTeapot, "teapot", "short and stout"), http.StatusTeapot, "teapot"},
		"/api/v1/test/notfound": {store.ErrNotFound, http.StatusNotFound, "not_found"},
		"/api/v1/test/conflict": {store.ErrConflict, http.StatusConflict, "conflict"},
		"/api/v1/test/boom":     {errors.New("boom"), http.StatusInternalServerError, "internal"},
		// 90.5 s from the fake clock's time rounds up to Retry-After 91.
		"/api/v1/test/locked": {&auth.LockedError{Until: time.UnixMilli(hubtest.StartMS).Add(90*time.Second + 500*time.Millisecond)},
			http.StatusTooManyRequests, "locked"},
	}
	for path, c := range cases {
		err := c.err
		e.Server.HandlePublic("GET "+path, func(w http.ResponseWriter, r *http.Request) { api.WriteError(w, r, err) })
	}
	for path, c := range cases {
		resp := e.DoRaw(hubtest.Anonymous, "GET", path, nil)
		if resp.Status != c.status || resp.ErrorCode() != c.code {
			t.Errorf("%s: %d %q; want %d %q", path, resp.Status, resp.ErrorCode(), c.status, c.code)
		}
		wantRetry := ""
		if c.code == "locked" {
			wantRetry = "91"
		}
		if got := resp.Header.Get("Retry-After"); got != wantRetry {
			t.Errorf("%s: Retry-After %q; want %q", path, got, wantRetry)
		}
	}
}
