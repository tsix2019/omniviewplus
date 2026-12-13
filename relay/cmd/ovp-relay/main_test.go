package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestRunServesAndStops(t *testing.T) {
	vars := map[string]string{"RELAY_LISTEN": "127.0.0.1:0"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	logs := &syncBuffer{}
	addr := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, func(k string) string { return vars[k] }, logs, func(a string) { addr <- a })
	}()

	var a string
	select {
	case a = <-addr:
	case err := <-done:
		t.Fatalf("run returned early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("the relay did not start listening")
	}
	resp, err := http.Get("http://" + a + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("healthz = %d %s", resp.StatusCode, body)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run = %v; want nil after shutdown", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the relay did not stop")
	}
	if n := strings.Count(logs.String(), "provider not configured"); n != 2 {
		t.Fatalf("%d 'provider not configured' lines; want 2:\n%s", n, logs)
	}
	// Every log line is a JSON object.
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var v map[string]any
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			t.Errorf("log line is not JSON: %q", line)
		}
	}
}

func TestRunRejectsHalfConfiguredAPNs(t *testing.T) {
	vars := map[string]string{"RELAY_LISTEN": "127.0.0.1:0", "APNS_KEY_ID": "KEYID12345"}
	err := run(context.Background(), func(k string) string { return vars[k] }, io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "APNS_KEY_FILE") {
		t.Fatalf("run = %v", err)
	}
}

// A key that is not a PKCS #8 P-256 key stops the relay before it listens,
// with a fixed text that names neither the file nor its contents.
func TestRunRejectsANonP256APNsKey(t *testing.T) {
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	p8 := filepath.Join(dir, "AuthKey_KEYID12345.p8")
	if err := os.WriteFile(p8, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{
		"RELAY_LISTEN": "127.0.0.1:0", "APNS_KEY_FILE": p8, "APNS_KEY_ID": "KEYID12345", "APNS_TEAM_ID": "TEAMID1234",
	}
	logs := &syncBuffer{}
	listened := false
	err = run(context.Background(), func(k string) string { return vars[k] }, logs, func(string) { listened = true })
	if want := "relay: APNS_KEY_FILE: the APNs key must be a P-256 EC key"; err == nil || err.Error() != want {
		t.Fatalf("run = %v; want %q", err, want)
	}
	if listened {
		t.Error("the relay listened with an unusable key")
	}
	if strings.Contains(logs.String(), dir) || strings.Contains(logs.String(), "PRIVATE KEY") {
		t.Errorf("the log names the key file or its contents:\n%s", logs)
	}
}

func TestVersionArgs(t *testing.T) {
	for args, want := range map[string]bool{"": false, "version": true, "--version": true, "serve": false} {
		if got := isVersion(strings.Fields(args)); got != want {
			t.Errorf("isVersion(%q) = %v; want %v", args, got, want)
		}
	}
}
