package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const waitTimeout = 30 * time.Second // upper bound for waits, not a sleep

// syncBuffer is a bytes.Buffer that may be written from another goroutine.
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

// isolateEnv makes the commands ignore the OVP_* variables of the machine
// running the tests.
func isolateEnv(t *testing.T) {
	t.Helper()
	old := getenv
	getenv = func(string) string { return "" }
	t.Cleanup(func() { getenv = old })
}

func runCmd(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	isolateEnv(t)
	var out, errOut bytes.Buffer
	code = run(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func createDatabase(t *testing.T, dir string) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(dir, "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestVersion(t *testing.T) {
	code, out, _ := runCmd(t, "version")
	if code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if strings.TrimSpace(out) != strings.TrimSpace(meta.VersionText("ovp-hub")) {
		t.Fatalf("version output:\n%s", out)
	}
	for _, want := range []string{"ovp-hub " + meta.Version, meta.RepoURL, "Contact: " + meta.ContactEmail} {
		if !strings.Contains(out, want) {
			t.Fatalf("version output lacks %q:\n%s", want, out)
		}
	}
}

func TestUnknownCommandAndHelp(t *testing.T) {
	code, _, errOut := runCmd(t, "frobnicate")
	if code != 2 || !strings.Contains(errOut, `unknown command "frobnicate"`) {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	for _, args := range [][]string{{"help"}, {"--help"}, {"serve", "-h"}} {
		code, out, _ := runCmd(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit code %d", args, code)
		}
		for _, want := range []string{"serve", "version", "backup", "doctor", "--data-dir", "OVP_LISTEN"} {
			if !strings.Contains(out, want) {
				t.Fatalf("%v: usage lacks %q:\n%s", args, want, out)
			}
		}
	}
	if code, _, errOut := runCmd(t, "serve", "--data-dir", t.TempDir(), "--report-interval", "1s"); code != 2 || !strings.Contains(errOut, "report_interval") {
		t.Fatalf("invalid config: code %d, stderr %q", code, errOut)
	}
}

func TestServe(t *testing.T) {
	isolateEnv(t)
	dir := filepath.Join(t.TempDir(), "data") // serve creates it
	addrc := make(chan net.Addr, 1)
	testOnListen = func(a net.Addr) { addrc <- a }
	t.Cleanup(func() { testOnListen = nil })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var logs syncBuffer
	done := make(chan int, 1)
	go func() {
		// No explicit "serve": it is the default command.
		done <- run(ctx, []string{"--data-dir", dir, "--listen", "127.0.0.1:0", "--backup-interval", "0"}, io.Discard, &logs)
	}()

	var addr string
	select {
	case a := <-addrc:
		addr = a.String()
	case code := <-done:
		t.Fatalf("serve exited early with code %d:\n%s", code, logs.String())
	case <-time.After(waitTimeout):
		t.Fatal("serve did not start listening")
	}

	resp, err := http.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || strings.TrimSpace(string(body)) != `{"status":"ok"}` {
		t.Fatalf("/healthz = %d %q", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("/healthz content type %q", ct)
	}

	resp, err = http.Get("http://" + addr + "/api/v1/devices")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("an unregistered route returned %d, want 404", resp.StatusCode)
	}

	// /ws/agent is wired to ingest: an unknown device token is closed with 4003.
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer ovp_dev_"+strings.Repeat("A", 43))
	dctx, dcancel := context.WithTimeout(context.Background(), waitTimeout)
	defer dcancel()
	c, _, err := websocket.Dial(dctx, "ws://"+addr+"/ws/agent", &websocket.DialOptions{
		HTTPHeader: hdr, Subprotocols: []string{ovpv1.Subprotocol}})
	if err != nil {
		t.Fatalf("dial /ws/agent: %v", err)
	}
	defer c.CloseNow()
	if _, _, err := c.Read(dctx); websocket.CloseStatus(err) != ovpv1.CloseBadToken {
		t.Fatalf("/ws/agent answered %v, want close code 4003", err)
	}

	for _, name := range []string{"ovp.db", "master.key"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("serve did not create %s: %v", name, err)
		}
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("serve exited with code %d:\n%s", code, logs.String())
		}
	case <-time.After(waitTimeout):
		t.Fatal("serve did not stop after its context was cancelled")
	}
	if _, err := http.Get("http://" + addr + "/healthz"); err == nil {
		t.Fatal("the listener is still open after shutdown")
	}
}

func TestServeFailsWhenPortIsTaken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	code, _, errOut := runCmd(t, "serve", "--data-dir", t.TempDir(), "--listen", ln.Addr().String(), "--backup-interval", "0")
	if code != 1 {
		t.Fatalf("exit code %d, want 1; stderr:\n%s", code, errOut)
	}
}

func TestBackupCommand(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(t.TempDir(), "snapshot.db")

	if code, _, errOut := runCmd(t, "backup", "--data-dir", dir, out); code != 1 || !strings.Contains(errOut, "no database") {
		t.Fatalf("backup without a database: code %d, stderr %q", code, errOut)
	}
	createDatabase(t, dir)
	if code, _, _ := runCmd(t, "backup", "--data-dir", dir); code != 2 {
		t.Fatalf("backup without a file argument: code %d, want 2", code)
	}

	code, stdout, errOut := runCmd(t, "backup", "--data-dir", dir, out)
	if code != 0 {
		t.Fatalf("backup: code %d, stderr %q", code, errOut)
	}
	if !strings.Contains(stdout, out) || !strings.Contains(stdout, "master.key") {
		t.Fatalf("backup output:\n%s", stdout)
	}
	// The snapshot is a complete database of its own.
	st, err := store.Open(context.Background(), out, clock.Real())
	if err != nil {
		t.Fatalf("the backup cannot be opened: %v", err)
	}
	st.Close()

	if code, _, _ := runCmd(t, "backup", "--data-dir", dir, out); code != 1 {
		t.Fatalf("backup onto an existing file: code %d, want 1 (never overwrite)", code)
	}
}

func TestDoctor(t *testing.T) {
	// A data directory that does not exist is a failure.
	missing := filepath.Join(t.TempDir(), "nope")
	code, out, _ := runCmd(t, "doctor", "--data-dir", missing)
	if code != 1 || !strings.Contains(out, "[fail] data directory") {
		t.Fatalf("missing data dir: code %d\n%s", code, out)
	}

	// An empty data directory is fine: nothing has been started yet.
	dir := t.TempDir()
	code, out, _ = runCmd(t, "doctor", "--data-dir", dir, "--min-free-mb", "0")
	if code != 0 || !strings.Contains(out, "[ok]   data directory") || !strings.Contains(out, "[warn] database") {
		t.Fatalf("empty data dir: code %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "master.key")); !os.IsNotExist(err) {
		t.Fatal("doctor must not create master.key")
	}

	createDatabase(t, dir)
	if _, err := secret.Open(dir, ""); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runCmd(t, "doctor", "--data-dir", dir, "--min-free-mb", "0")
	if code != 0 {
		t.Fatalf("healthy data dir: code %d\n%s", code, out)
	}
	for _, want := range []string{"[ok]   master key", "[ok]   database", "integrity ok", "[ok]   disk space", "[warn] backups"} {
		if !strings.Contains(out, want) {
			t.Fatalf("doctor output lacks %q:\n%s", want, out)
		}
	}

	// A damaged key file and an impossible free-space requirement both fail.
	if err := os.WriteFile(filepath.Join(dir, "master.key"), []byte("not a key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runCmd(t, "doctor", "--data-dir", dir, "--min-free-mb", "2000000000")
	if code != 1 || !strings.Contains(out, "[fail] master key") || !strings.Contains(out, "[fail] disk space") {
		t.Fatalf("damaged data dir: code %d\n%s", code, out)
	}
}
