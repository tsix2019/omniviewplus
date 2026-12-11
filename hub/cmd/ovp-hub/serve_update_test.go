package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/update"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

// fakeSelfUpdate replaces the hub's self-update state. With pending set it
// stands in for a hub that was just replaced by "ovp-hub update" and has not
// been confirmed yet.
type fakeSelfUpdate struct {
	pending               bool
	confirmed, rolledBack atomic.Int32
}

func fakeUpdate(t *testing.T, pending bool) *fakeSelfUpdate {
	t.Helper()
	f := &fakeSelfUpdate{pending: pending}
	old := hubSelfUpdate
	hubSelfUpdate = update.SelfUpdate{
		Pending:  func() bool { return f.pending },
		Confirm:  func() error { f.confirmed.Add(1); return nil },
		Rollback: func() error { f.rolledBack.Add(1); return nil },
	}
	t.Cleanup(func() { hubSelfUpdate = old })
	return f
}

func (f *fakeSelfUpdate) want(t *testing.T, when string, confirmed, rolledBack int32) {
	t.Helper()
	if c, r := f.confirmed.Load(), f.rolledBack.Load(); c != confirmed || r != rolledBack {
		t.Fatalf("%s: confirmed %d, rolled back %d; want %d, %d", when, c, r, confirmed, rolledBack)
	}
}

const bundledAgent = "ovp-agent_0.0.1_linux_amd64"

// withBundledAgents points the hub at an agents/ directory holding one agent
// binary, as shipped next to ovp-hub in a release, and returns a function
// that waits until the hub's import of that directory has finished.
func withBundledAgents(t *testing.T) (waitImport func()) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, bundledAgent), []byte("agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldDir, oldHook := bundledAgentsDir, testOnBundledImport
	done := make(chan struct{})
	bundledAgentsDir = func() (string, error) { return dir, nil }
	testOnBundledImport = func() { close(done) }
	t.Cleanup(func() { bundledAgentsDir, testOnBundledImport = oldDir, oldHook })
	return func() {
		t.Helper()
		select {
		case <-done:
		case <-time.After(waitTimeout):
			t.Fatal("the bundled agents were not imported")
		}
	}
}

// storedAgents lists the agent files in the data directory's repository.
func storedAgents(t *testing.T, dataDir string) []update.AgentFile {
	t.Helper()
	r, err := update.OpenRepo(filepath.Join(dataDir, "agents"))
	if err != nil {
		t.Fatal(err)
	}
	return r.List("")
}

// wantBundledAgentServed checks that the running hub serves the bundled agent
// and stored it in its data directory.
func wantBundledAgentServed(t *testing.T, s *server, dataDir string) {
	t.Helper()
	if code, _, body := httpGet(t, &http.Client{}, "http://"+s.addr+"/dl/"+bundledAgent); code != 200 || body != "agent" {
		t.Fatalf("GET /dl/%s = %d %q, want 200 \"agent\"", bundledAgent, code, body)
	}
	if got := storedAgents(t, dataDir); len(got) != 1 || got[0].Name != bundledAgent {
		t.Fatalf("stored agents = %+v, want only %s", got, bundledAgent)
	}
}

// TestServeMountsUpdateAndInstaller checks the wiring added at "wire:update":
// the public installer routes on the root mux and the update routes behind
// the API's setup gate.
func TestServeMountsUpdateAndInstaller(t *testing.T) {
	s := startServe(t, filepath.Join(t.TempDir(), "data"))
	base := "http://" + s.addr
	c := &http.Client{}

	for _, path := range []string{"/install.sh", "/install.ps1"} {
		code, hdr, body := httpGet(t, c, base+path)
		if code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "text/plain") || !strings.Contains(body, "http://"+s.addr) {
			t.Fatalf("GET %s = %d %q; want the script with the hub address", path, code, hdr.Get("Content-Type"))
		}
	}
	if code, _, _ := httpGet(t, c, base+"/dl/SHA256SUMS"); code != 200 {
		t.Fatalf("GET /dl/SHA256SUMS = %d, want 200", code)
	}
	if code, _, _ := httpGet(t, c, base+"/dl/master.key"); code != 404 {
		t.Fatalf("GET /dl/master.key = %d, want 404", code)
	}
	if code, _, body := httpGet(t, c, base+"/api/v1/system/about"); code != 409 || !strings.Contains(body, "setup_required") {
		t.Fatalf("GET /api/v1/system/about before setup = %d %q; want 409 setup_required", code, body)
	}

	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}

// Once listening, a pending update is confirmed and only then are the
// bundled agents imported.
func TestServeConfirmsPendingUpdateOnceListening(t *testing.T) {
	f := fakeUpdate(t, true)
	waitImport := withBundledAgents(t)
	dataDir := filepath.Join(t.TempDir(), "data")
	s := startServe(t, dataDir)
	// startServe returns after testOnListen, which runs after the
	// confirmation; the import runs in the background.
	f.want(t, "after listening", 1, 0)
	waitImport()
	wantBundledAgentServed(t, s, dataDir)
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	f.want(t, "after stopping", 1, 0)
}

// Without a pending update the bundled agents are imported after listening
// too, and nothing is confirmed or rolled back.
func TestServeImportsBundledAgentsWithoutPendingUpdate(t *testing.T) {
	f := fakeUpdate(t, false)
	waitImport := withBundledAgents(t)
	dataDir := filepath.Join(t.TempDir(), "data")
	s := startServe(t, dataDir)
	waitImport()
	wantBundledAgentServed(t, s, dataDir)
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	f.want(t, "after stopping", 0, 0)
}

// An updated hub that fails to start is rolled back and must not leave its
// bundled (newer) agents in the data directory for the restored hub to serve.
func TestServeRollsBackPendingUpdateWhenStartFails(t *testing.T) {
	f := fakeUpdate(t, true)
	withBundledAgents(t)
	dataDir := t.TempDir()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	code, _, errOut := runCmd(t, "serve", "--data-dir", dataDir, "--listen", ln.Addr().String(), "--backup-interval", "0")
	if code != selfupdate.ExitRolledBack {
		t.Fatalf("exit code %d, want %d; stderr:\n%s", code, selfupdate.ExitRolledBack, errOut)
	}
	f.want(t, "after the failed start", 0, 1)
	if got := storedAgents(t, dataDir); len(got) != 0 {
		t.Fatalf("a failed start imported bundled agents: %+v", got)
	}
}

// A hub told to stop while starting says nothing about the new binary: the
// update stays pending for the next start to settle.
func TestServeLeavesUpdatePendingWhenStoppedDuringStartup(t *testing.T) {
	f := fakeUpdate(t, true)
	withBundledAgents(t)
	dataDir := t.TempDir()
	// The taken port makes sure the start fails, whether or not an earlier
	// step notices the cancelled context first.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	isolateEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code := run(ctx, []string{"serve", "--data-dir", dataDir, "--listen", ln.Addr().String(), "--backup-interval", "0"}, io.Discard, io.Discard)
	if code != 1 {
		t.Fatalf("exit code %d, want 1", code)
	}
	f.want(t, "after the interrupted start", 0, 0)
	if got := storedAgents(t, dataDir); len(got) != 0 {
		t.Fatalf("an interrupted start imported bundled agents: %+v", got)
	}
}
