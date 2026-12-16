package main

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

// serve registers the per-client traffic routes of hub/clients as
// openapi.yaml describes them (never below operator), with the configured
// retention and the hub's secret box: a masked list derives its key from it.
func TestServeRegistersClientRoutes(t *testing.T) {
	routes := make(chan []api.Route, 1)
	testOnAPI = func(s *api.Server) { routes <- s.Routes() }
	t.Cleanup(func() { testOnAPI = nil })
	dir := filepath.Join(t.TempDir(), "data")
	s := startServe(t, dir)
	registered := <-routes
	base := "http://" + s.addr

	doc, err := openapi3.NewLoader().LoadFromFile(hubtest.SpecPath())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"GET /api/v1/devices/{id}/clients":         "operator",
		"GET /api/v1/devices/{id}/clients/history": "operator",
		"GET /api/v1/system/clients":               "admin",
		"PUT /api/v1/system/clients":               "admin",
	}
	found := 0
	for _, rt := range registered {
		role, ok := want[rt.Pattern]
		if !ok {
			continue
		}
		found++
		method, path, _ := strings.Cut(rt.Pattern, " ")
		item := doc.Paths.Value(path)
		if item == nil || item.GetOperation(method) == nil {
			t.Errorf("%s is not described in proto/openapi.yaml", rt.Pattern)
			continue
		}
		described, _ := item.GetOperation(method).Extensions["x-min-role"].(string)
		if rt.Public || string(rt.Min) != role || described != role {
			t.Errorf("%s: code says public=%v min=%q, openapi.yaml says %q; want %s", rt.Pattern, rt.Public, rt.Min, described, role)
		}
	}
	if found != len(want) {
		t.Errorf("%d of the %d clients routes are registered", found, len(want))
	}

	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: waitTimeout}
	if code, body := send(t, c, base, "POST", "/api/v1/setup", setupJSON(t, dir)); code != 201 {
		t.Fatalf("POST /api/v1/setup = %d %s", code, body)
	}
	if code, body := send(t, c, base, "POST", "/api/v1/devices", `{"name":"router"}`); code != 201 {
		t.Fatalf("POST /api/v1/devices = %d %s", code, body)
	}
	code, body := send(t, c, base, "PUT", "/api/v1/system/clients", `{"mask_mac":true}`)
	var set struct {
		MaskMAC        bool  `json:"mask_mac"`
		RetentionHours int64 `json:"retention_hours"`
	}
	if err := json.Unmarshal([]byte(body), &set); err != nil || code != 200 || !set.MaskMAC || set.RetentionHours != 720 {
		t.Errorf("PUT /api/v1/system/clients = %d %s; want masking on and the default 720 hours", code, body)
	}
	if code, body := send(t, c, base, "GET", "/api/v1/devices/1/clients", ""); code != 200 || !strings.Contains(body, `"mask_mac":true`) {
		t.Errorf("GET /api/v1/devices/1/clients = %d %s", code, body)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}
