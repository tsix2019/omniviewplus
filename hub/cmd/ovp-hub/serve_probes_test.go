package main

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The hub-run probes are wired into serve: the public heartbeat route of
// hub/prober is mounted (HEAD gets its own 405, not the JSON 404 of an
// unknown path), and a hub probe created through the API is run by the
// scheduler (it ticks every five seconds) without any agent.
func TestServeRunsHubProbes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s := startServe(t, dir)
	base := "http://" + s.addr
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	resp, err := c.Post(base+"/api/v1/setup", "application/json", strings.NewReader(setupJSON(t, dir)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/v1/setup = %d", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodHead, base+"/api/v1/push/ovp_hb_"+strings.Repeat("A", 43), nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed || resp.Header.Get("Allow") != "GET, POST" {
		t.Errorf("HEAD /api/v1/push/{token} = %d, Allow %q; want 405 and GET, POST", resp.StatusCode, resp.Header.Get("Allow"))
	}
	code, _, body := httpGet(t, http.DefaultClient, base+"/api/v1/push/ovp_hb_"+strings.Repeat("A", 43))
	if code != http.StatusNotFound || !strings.Contains(body, `"not_found"`) {
		t.Errorf("GET of an unknown heartbeat token = %d %s; want 404 not_found", code, body)
	}

	// A tcp probe of the hub's own listener: allowed by the default
	// OVP_HUB_PROBE_ALLOW=any.
	in := `{"name":"self","kind":"tcp","target":"` + s.addr + `","interval_sec":10}`
	req, _ = http.NewRequest(http.MethodPost, base+"/api/v1/probes", strings.NewReader(in))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	resp, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/probes = %d", resp.StatusCode)
	}
	deadline := time.Now().Add(waitTimeout)
	for {
		code, _, body := httpGet(t, c, base+"/api/v1/probes")
		var list struct {
			Items []struct {
				LastOK *bool `json:"last_ok"`
			} `json:"items"`
		}
		if code != 200 || json.Unmarshal([]byte(body), &list) != nil || len(list.Items) != 1 {
			t.Fatalf("GET /api/v1/probes = %d %s", code, body)
		}
		if ok := list.Items[0].LastOK; ok != nil {
			if !*ok {
				t.Errorf("the hub's probe of its own listener failed: %s", body)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the hub probe was never run")
		}
		time.Sleep(100 * time.Millisecond) // polling a real-time scheduler
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}

// A bad hub probe allowlist stops serve before it listens and says why
// (config.Load names the source: the flag here, OVP_HUB_PROBE_ALLOW when it
// comes from the environment). config.Load refuses the value before serve
// wires anything, so this is a regression guard for the configuration check,
// not a test of the prober wiring: it passes without that wiring too.
func TestServeRefusesBadHubProbeAllow(t *testing.T) {
	code, _, errOut := runCmd(t, "serve", "--data-dir", t.TempDir(), "--listen", "127.0.0.1:0", "--backup-interval", "0", "--hub-probe-allow", "10.0.0.0/99")
	if code == 0 || !strings.Contains(errOut, "--hub-probe-allow") || !strings.Contains(errOut, "10.0.0.0/99") {
		t.Fatalf("exit code %d, stderr:\n%s\nwant a non-zero exit naming --hub-probe-allow and the bad entry", code, errOut)
	}
}
