package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/proto/meta"
)

// bearer makes a request with an API, phone or widget token and returns the
// status and body.
func bearer(t *testing.T, base, token, method, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: waitTimeout}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(b))
}

// fakeRelay is a push relay that records what it is sent and answers every
// message with the result in answer.
type fakeRelay struct {
	*httptest.Server
	mu     sync.Mutex
	got    []map[string]any
	answer string // the result object of each message, for example {"ok":true}
}

func newFakeRelay(t *testing.T) *fakeRelay {
	t.Helper()
	f := &fakeRelay{answer: `{"ok":true}`}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/push" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Messages []map[string]any `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.got = append(f.got, req.Messages...)
		results := make([]string, len(req.Messages))
		for i := range results {
			results[i] = f.answer
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"results":[`+strings.Join(results, ",")+`]}`)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeRelay) received() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.got...)
}

func (f *fakeRelay) setAnswer(a string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answer = a
}

// ovp-hub adds the app channel to its own dispatcher with the built-in relay
// meta.PushRelayURL (p4-01 Task 9, preflight C1), next to the phone routes.
// Serve starts twice in one process: a global registration of the app
// channel would panic on the second start.
func TestServeWiresTheAppChannel(t *testing.T) {
	relay := newFakeRelay(t)
	saved := meta.PushRelayURL
	t.Cleanup(func() { meta.PushRelayURL = saved })
	dir := filepath.Join(t.TempDir(), "data")
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: waitTimeout}

	// First start: no built-in relay, as v0.6.0 ships (user decision 3).
	meta.PushRelayURL = ""
	s := startServe(t, dir)
	base := "http://" + s.addr
	if code, body := send(t, c, base, "POST", "/api/v1/setup", setupJSON(t, dir)); code != 201 {
		t.Fatalf("POST /api/v1/setup = %d %s", code, body)
	}
	// The type exists; its own check refuses a channel with no relay at all.
	code, body := send(t, c, base, "POST", "/api/v1/channels", `{"name":"phones","type":"app","config":{}}`)
	var e struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	_ = json.Unmarshal([]byte(body), &e)
	if code != 400 || e.Error.Code != "bad_request" || !strings.Contains(e.Error.Message, "push relay is not configured") {
		t.Fatalf("app channel without any relay = %d %s", code, body)
	}

	// A phone signs in; no app channel exists yet, so it is told push is off.
	code, body = send(t, c, base, "POST", "/api/v1/mobile/login",
		`{"username":"root","password":"correct horse battery","name":"Pixel","platform":"android","app_version":"0.6.0"}`)
	var login struct {
		Token string `json:"token"`
		Hub   struct {
			PushAvailable bool `json:"push_available"`
		} `json:"hub"`
	}
	if err := json.Unmarshal([]byte(body), &login); err != nil || code != 200 ||
		!strings.HasPrefix(login.Token, "ovp_mob_") || login.Hub.PushAvailable {
		t.Fatalf("POST /api/v1/mobile/login = %d %s", code, body)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}

	// Second start, as a build with OVP_PUSH_RELAY_URL set: an app channel
	// that names no relay uses the built-in one.
	meta.PushRelayURL = relay.URL
	s = startServe(t, dir)
	base = "http://" + s.addr
	code, body = send(t, c, base, "POST", "/api/v1/channels", `{"name":"phones","type":"app","config":{}}`)
	var ch struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &ch); err != nil || code != 201 || ch.ID == 0 {
		t.Fatalf("app channel on the built-in relay = %d %s", code, body)
	}
	code, body = bearer(t, base, login.Token, "PUT", "/api/v1/mobile/push",
		`{"provider":"fcm","token":"fcm-token","min_severity":"info","privacy":"full"}`)
	if code != 200 || body != `{"registered":true,"push_available":true}` {
		t.Fatalf("PUT /api/v1/mobile/push = %d %s", code, body)
	}

	// A test send reaches the phone through the relay.
	testPath := "/api/v1/channels/" + strconv.FormatInt(ch.ID, 10) + "/test"
	if code, body := send(t, c, base, "POST", testPath, ""); code != 200 || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("POST %s = %d %s", testPath, code, body)
	}
	got := relay.received()
	if len(got) != 1 || got[0]["token"] != "fcm-token" || got[0]["provider"] != "fcm" || got[0]["title"] != "[TEST] Test notification" {
		t.Fatalf("relay received %v", got)
	}

	// The relay calls the token invalid: the hub clears the phone's push
	// registration but keeps the phone. (A second channel: the test route
	// allows one test per channel every 10 seconds.)
	relay.setAnswer(`{"ok":false,"error":"invalid_token"}`)
	code, body = send(t, c, base, "POST", "/api/v1/channels", `{"name":"phones 2","type":"app","config":{}}`)
	if err := json.Unmarshal([]byte(body), &ch); err != nil || code != 201 {
		t.Fatalf("second app channel = %d %s", code, body)
	}
	testPath = "/api/v1/channels/" + strconv.FormatInt(ch.ID, 10) + "/test"
	if code, body := send(t, c, base, "POST", testPath, ""); code != 200 {
		t.Fatalf("POST %s = %d %s", testPath, code, body)
	}
	if got := relay.received(); len(got) != 2 || got[1]["token"] != "fcm-token" {
		t.Fatalf("relay received %v", got)
	}
	code, body = bearer(t, base, login.Token, "GET", "/api/v1/me/mobile-devices", "")
	var list struct {
		Items []struct {
			PushEnabled bool `json:"push_enabled"`
			Current     bool `json:"current"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil || code != 200 || len(list.Items) != 1 ||
		!list.Items[0].Current || list.Items[0].PushEnabled {
		t.Fatalf("phones after an invalid token = %d %s", code, body)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}
