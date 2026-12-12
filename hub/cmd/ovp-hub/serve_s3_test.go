package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeHubConfig writes <dir>/config.yaml (dir is created).
func writeHubConfig(t *testing.T, dir, yaml string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
}

// An incomplete backup.s3 section stops serve before it listens and says
// what is missing; so does a plain http endpoint on a LAN host without the
// s3_allow_http opt-in (decision D27).
func TestServeRefusesIncompleteS3Config(t *testing.T) {
	for name, tc := range map[string]struct{ yaml, want string }{
		"no bucket": {"backup:\n  s3:\n    endpoint: https://s3.example.com\n", "backup.s3.bucket is required"},
		"http lan": {"backup:\n  s3:\n    endpoint: http://10.0.0.5:9000\n    bucket: b\n    access_key: a\n    secret_key: very-secret\n",
			"s3_allow_http"},
	} {
		dir := t.TempDir()
		writeHubConfig(t, dir, tc.yaml)
		code, _, errOut := runCmd(t, "serve", "--data-dir", dir, "--listen", "127.0.0.1:0", "--backup-interval", "0")
		if code == 0 || !strings.Contains(errOut, tc.want) || strings.Contains(errOut, "very-secret") {
			t.Fatalf("%s: exit code %d, stderr:\n%s\nwant a non-zero exit naming %q", name, code, errOut, tc.want)
		}
	}
}

// warnLines returns the WARN lines of logs that contain sub.
func warnLines(logs, sub string) []string {
	var out []string
	for _, line := range strings.Split(logs, "\n") {
		if strings.Contains(line, "level=WARN") && strings.Contains(line, sub) {
			out = append(out, line)
		}
	}
	return out
}

// With --s3-allow-http=true a LAN http endpoint is accepted and serve warns;
// the flag alone, or with a loopback http endpoint, is not worth a warning.
func TestServeS3AllowHTTPWarns(t *testing.T) {
	for name, tc := range map[string]struct {
		yaml string
		warn bool
	}{
		"lan http": {"backup:\n  s3:\n    endpoint: http://10.0.0.5:9000\n    bucket: b\n    access_key: a\n    secret_key: very-secret\n", true},
		"loopback": {"backup:\n  s3:\n    endpoint: http://127.0.0.1:9000\n    bucket: b\n    access_key: a\n    secret_key: very-secret\n", false},
		"no s3":    {"log_level: info\n", false},
	} {
		dir := filepath.Join(t.TempDir(), "data")
		writeHubConfig(t, dir, tc.yaml)
		s := startServeArgs(t, dir, "--s3-allow-http=true")
		if code := s.stop(t); code != 0 {
			t.Fatalf("%s: serve exited with code %d:\n%s", name, code, s.logs.String())
		}
		if got := len(warnLines(s.logs.String(), "s3_allow_http")) > 0; got != tc.warn || strings.Contains(s.logs.String(), "very-secret") {
			t.Fatalf("%s: s3_allow_http warning = %v, want %v (or the secret was logged):\n%s", name, got, tc.warn, s.logs.String())
		}
	}
}

// Keys without endpoint and bucket leave S3 off; serve says so once,
// without the secret.
func TestServeWarnsAboutPartlySetS3(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	writeHubConfig(t, dir, "backup:\n  s3:\n    access_key: AKIA-access-id\n    secret_key: very-secret\n")
	s := startServe(t, dir)
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	logs := s.logs.String()
	if n := len(warnLines(logs, "S3 backup is off")); n != 1 || strings.Contains(logs, "very-secret") || strings.Contains(logs, "AKIA-access-id") {
		t.Fatalf("want one warning that S3 is off and no key in the logs:\n%s", logs)
	}

	// A complete configuration or none at all: no such warning.
	dir = filepath.Join(t.TempDir(), "data")
	s = startServe(t, dir)
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	if n := len(warnLines(s.logs.String(), "S3 backup is off")); n != 0 {
		t.Fatalf("warning without any S3 setting:\n%s", s.logs.String())
	}
}

type s3Status struct {
	Configured bool   `json:"configured"`
	Endpoint   string `json:"endpoint"`
	LastObject string `json:"last_object"`
	LastError  string `json:"last_error"`
}

// TestServeUploadsBackupsToS3 checks the backups3 wiring: a backup made
// through the API succeeds locally although S3 is unreachable, the upload
// failure reaches GET /api/v1/system/s3, and no key is logged or returned.
func TestServeUploadsBackupsToS3(t *testing.T) {
	// A loopback port that refuses connections.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := ln.Addr().String()
	ln.Close()

	dir := filepath.Join(t.TempDir(), "data")
	writeHubConfig(t, dir, "backup:\n  s3:\n    endpoint: http://"+dead+"\n    bucket: ovp\n    prefix: hub\n"+
		"    access_key: AKIA-access-id\n    secret_key: very-secret\n    keep: 3\n")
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

	status := func() (s3Status, string) {
		code, _, body := httpGet(t, c, base+"/api/v1/system/s3")
		if code != 200 {
			t.Fatalf("GET /api/v1/system/s3 = %d %s", code, body)
		}
		var st s3Status
		if err := json.Unmarshal([]byte(body), &st); err != nil {
			t.Fatal(err)
		}
		return st, body
	}
	if st, _ := status(); !st.Configured || st.Endpoint != "http://"+dead || st.LastError != "" {
		t.Fatalf("status before any backup = %+v", st)
	}

	req, _ := http.NewRequest(http.MethodPost, base+"/api/v1/system/backups", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	resp, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/v1/system/backups = %d; the local backup must succeed while S3 is down", resp.StatusCode)
	}

	deadline := time.After(waitTimeout)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	var st s3Status
	var body string
	for st.LastError == "" {
		select {
		case <-tick.C:
		case <-deadline:
			t.Fatalf("the upload failure never reached the status route; logs:\n%s", s.logs.String())
		}
		st, body = status()
	}
	if st.LastObject != "" || strings.Contains(body, "very-secret") || strings.Contains(body, "AKIA-access-id") {
		t.Fatalf("status after the failed upload = %s", body)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	logs := s.logs.String()
	if !strings.Contains(logs, "s3 backup enabled") || !strings.Contains(logs, "s3 backup step failed") ||
		strings.Contains(logs, "very-secret") || strings.Contains(logs, "AKIA-access-id") {
		t.Fatalf("logs:\n%s", logs)
	}
	backups, _ := filepath.Glob(filepath.Join(dir, "backups", "ovp-*.db"))
	if len(backups) != 1 {
		t.Fatalf("local backups = %v, want one", backups)
	}
}
