package main

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/update"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

// fakeSelfUpdate stands in for a hub that was just replaced by "ovp-hub
// update" and has not been confirmed yet.
type fakeSelfUpdate struct {
	confirmed, rolledBack atomic.Int32
}

func pendingSelfUpdate(t *testing.T) *fakeSelfUpdate {
	t.Helper()
	f := &fakeSelfUpdate{}
	old := hubSelfUpdate
	hubSelfUpdate = update.SelfUpdate{
		Pending:  func() bool { return true },
		Confirm:  func() error { f.confirmed.Add(1); return nil },
		Rollback: func() error { f.rolledBack.Add(1); return nil },
	}
	t.Cleanup(func() { hubSelfUpdate = old })
	return f
}

const bundledAgent = "ovp-agent_0.0.1_linux_amd64"

// withBundledAgents points the hub at an agents/ directory holding one agent
// binary, as shipped next to ovp-hub in a release.
func withBundledAgents(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, bundledAgent), []byte("agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := bundledAgentsDir
	bundledAgentsDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { bundledAgentsDir = old })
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

func TestServeConfirmsPendingUpdateOnceListening(t *testing.T) {
	f := pendingSelfUpdate(t)
	s := startServe(t, filepath.Join(t.TempDir(), "data"))
	// startServe returns after testOnListen, which runs after the
	// confirmation.
	if c, r := f.confirmed.Load(), f.rolledBack.Load(); c != 1 || r != 0 {
		t.Fatalf("after listening: confirmed %d, rolled back %d; want 1, 0", c, r)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	if c, r := f.confirmed.Load(), f.rolledBack.Load(); c != 1 || r != 0 {
		t.Fatalf("after stopping: confirmed %d, rolled back %d; want 1, 0", c, r)
	}
}

// An updated hub that fails to start must not leave its bundled (newer)
// agents in the data directory for the rolled-back hub to serve.
func TestServeRollsBackPendingUpdateWhenStartFails(t *testing.T) {
	f := pendingSelfUpdate(t)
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
	if c, r := f.confirmed.Load(), f.rolledBack.Load(); c != 0 || r != 1 {
		t.Fatalf("confirmed %d, rolled back %d; want 0, 1", c, r)
	}
	if got := storedAgents(t, dataDir); len(got) != 0 {
		t.Fatalf("a failed start imported bundled agents: %+v", got)
	}
}
