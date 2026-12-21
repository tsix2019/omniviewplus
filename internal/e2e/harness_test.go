//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/hub/update"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

// Request bodies defined by proto/openapi.yaml (written by the API plan).
const (
	setupBody       = `{"username":"admin","password":"e2e-correct-horse-battery","setup_code":%q}`
	loginBody       = `{"username":"admin","password":"e2e-correct-horse-battery"}`
	enrollTokenBody = `{"name":"e2e"}`
)

const (
	metaVersionVar = "github.com/tsix2019/omniviewplus/proto/meta.Version"
	reportInterval = 5 * time.Second // the smallest OVP_REPORT_INTERVAL the hub accepts
)

// Binaries built once for the whole package. hubDev is built without a
// version (it reports "dev"), so it imports and pushes bundled agents of any
// version; hub 0.0.1 only handles agents up to its own version.
var bins struct{ hub, hubDev, agentV1, agentV2, agentV3 string }

func TestMain(m *testing.M) {
	os.Exit(buildAndRun(m))
}

func buildAndRun(m *testing.M) int {
	dir, err := os.MkdirTemp("", "ovp-e2e-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	defer os.RemoveAll(dir)
	root, err := repoRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	for _, b := range []struct {
		out            *string
		name, pkg, ver string
	}{
		{&bins.hub, "ovp-hub", "./hub/cmd/ovp-hub", "0.0.1"},
		{&bins.hubDev, "ovp-hub-dev", "./hub/cmd/ovp-hub", ""}, // no version: "dev"
		{&bins.agentV1, "ovp-agent-0.0.1", "./agent/cmd/ovp-agent", "0.0.1"},
		{&bins.agentV2, "ovp-agent-0.0.2", "./agent/cmd/ovp-agent", "0.0.2"},
		{&bins.agentV3, "ovp-agent-0.0.3", "./agent/cmd/ovp-agent", "0.0.3"},
	} {
		*b.out = filepath.Join(dir, exeName(b.name))
		args := []string{"build", "-tags", "nowebui,ovp_devkey"} // development key: pushed upgrades are checked by SHA-256 only
		if b.ver != "" {
			args = append(args, "-ldflags", "-X "+metaVersionVar+"="+b.ver)
		}
		cmd := exec.Command("go", append(args, "-o", *b.out, b.pkg)...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "e2e: build %s: %v\n%s", b.name, err, out)
			return 1
		}
	}
	return m.Run()
}

func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above the test directory")
		}
		dir = parent
	}
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// waitFor polls cond until it holds or the deadline passes.
func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s", timeout, what)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// logBuffer collects process output from several goroutines.
type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// cleanEnv is the test's environment without any OVP_* variable, plus extra.
func cleanEnv(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "OVP_") {
			env = append(env, kv)
		}
	}
	return append(env, extra...)
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

// startCmd starts the command that newCmd builds. On Linux, starting a binary
// that was just copied can fail with ETXTBSY while a fork made by a parallel
// test still holds the copy's write descriptor (golang.org/issue/22315); that
// error is retried with a fresh Cmd until a deadline.
func startCmd(newCmd func() *exec.Cmd) (*exec.Cmd, error) {
	deadline := time.Now().Add(10 * time.Second)
	for {
		cmd := newCmd()
		err := cmd.Start()
		if err == nil || !errors.Is(err, syscall.ETXTBSY) || time.Now().After(deadline) {
			return cmd, err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// ---------------------------------------------------------------- hub ----

type Hub struct {
	t       *testing.T
	Dir     string // holds the ovp-hub binary and its agents/ directory
	DataDir string
	Addr    string
	URL     string

	client *http.Client // keeps the admin session cookie
	log    *logBuffer

	// Kill may run on an agent supervisor goroutine (a SetBeforeRestart
	// hook), so the process fields are guarded by mu.
	mu       sync.Mutex
	cmd      *exec.Cmd
	exited   chan struct{} // closed once cmd has exited
	logShown bool          // a failure message already contains the hub log

	dbMu   sync.Mutex
	dbConn *sql.DB

	started bool // Start has succeeded once; later starts keep Addr
}

// NewHub prepares a hub 0.0.1 in its own directory; it is not started yet.
func NewHub(t *testing.T) *Hub {
	t.Helper()
	return newHubFrom(t, bins.hub)
}

// newHubFrom prepares a hub that runs a copy of src (bins.hub or bins.hubDev).
func newHubFrom(t *testing.T, src string) *Hub {
	t.Helper()
	dir := t.TempDir()
	h := &Hub{t: t, Dir: dir, DataDir: filepath.Join(dir, "data"), Addr: freeAddr(t), log: &logBuffer{}}
	h.URL = "http://" + h.Addr
	copyFile(t, src, h.exe())
	jar, _ := cookiejar.New(nil)
	h.client = &http.Client{Jar: jar, Timeout: 15 * time.Second}
	t.Cleanup(func() {
		h.Kill()
		h.dbMu.Lock()
		if h.dbConn != nil {
			h.dbConn.Close()
			h.dbConn = nil
		}
		h.dbMu.Unlock()
		if t.Failed() && !h.logShown {
			t.Logf("---- hub log ----\n%s", h.log.String())
		}
	})
	return h
}

func (h *Hub) exe() string { return filepath.Join(h.Dir, exeName("ovp-hub")) }

// BundleAgent places an agent binary where the hub imports bundled agents
// from at start-up. Call it before Start.
func (h *Hub) BundleAgent(version, src string) {
	h.t.Helper()
	name := update.AgentFileName(version, runtime.GOOS, ghrelease.ArchName(runtime.GOARCH))
	copyFile(h.t, src, filepath.Join(h.Dir, "agents", name))
}

// Start runs the hub and waits for /healthz. freeAddr only reserves a port
// for a moment, so a parallel test can take it before the hub binds it; on
// the first start, before anything knows the address, Start then moves the
// hub to another port. Later starts (restarts) keep the address agents use.
func (h *Hub) Start() {
	h.t.Helper()
	for attempt := 1; ; attempt++ {
		if h.start(!h.started && attempt < 3) {
			h.started = true
			return
		}
		h.Addr = freeAddr(h.t)
		h.URL = "http://" + h.Addr
		h.t.Logf("hub port taken by another test; retrying on %s", h.Addr)
	}
}

// start runs the hub once. It reports false if the hub exited because its
// port was taken and retry is allowed; every other failure is fatal.
func (h *Hub) start(retry bool) bool {
	h.t.Helper()
	logStart := h.log.String()
	cmd, err := startCmd(func() *exec.Cmd {
		cmd := exec.Command(h.exe(), "serve")
		cmd.Env = cleanEnv(
			"OVP_LISTEN="+h.Addr,
			"OVP_DATA_DIR="+h.DataDir,
			"OVP_PUBLIC_URL="+h.URL,
			"OVP_REPORT_INTERVAL=5s",
			"OVP_UPDATE_CHECK=false", // e2e tests never contact GitHub
			"OVP_BACKUP_INTERVAL=0",
			"OVP_LOG_LEVEL=debug",
		)
		cmd.Stdout, cmd.Stderr = h.log, h.log
		return cmd
	})
	if err != nil {
		h.t.Fatalf("start hub: %v", err)
	}
	exited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(exited)
	}()
	h.mu.Lock()
	h.cmd, h.exited = cmd, exited
	h.mu.Unlock()
	probe := &http.Client{Timeout: 2 * time.Second}
	portTaken := false
	waitFor(h.t, 30*time.Second, "the hub to answer /healthz", func() bool {
		select {
		case <-exited: // e.g. the port was taken meanwhile, or a bad setting
			out := strings.TrimPrefix(h.log.String(), logStart)
			if retry && strings.Contains(out, "address already in use") {
				h.mu.Lock()
				h.cmd, h.exited = nil, nil
				h.mu.Unlock()
				portTaken = true
				return true
			}
			h.logShown = true
			h.t.Fatalf("the hub exited before answering /healthz: %v\n---- hub log ----\n%s", waitErr, h.log.String())
		default:
		}
		resp, err := probe.Get(h.URL + "/healthz")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	})
	return !portTaken
}

// Kill stops the hub abruptly, like a crash or power loss.
// It is safe to call from an agent supervisor hook.
func (h *Hub) Kill() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cmd == nil {
		return
	}
	h.cmd.Process.Kill() // fails harmlessly if the hub has already exited
	<-h.exited
	h.cmd, h.exited = nil, nil
}

// post sends a JSON POST the way the web panel does.
func (h *Hub) post(path, body string) (int, []byte) {
	h.t.Helper()
	req, err := http.NewRequest(http.MethodPost, h.URL+path, strings.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", h.URL)
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// setupCodeFile is the file in the data directory that holds the one-time
// setup code while no administrator exists (api.SetupCodeFile).
const setupCodeFile = "setup-code"

// Setup creates the administrator with the one-time setup code the hub
// wrote to <data_dir>/setup-code, and signs in. A setup without the code is
// refused first.
func (h *Hub) Setup() {
	h.t.Helper()
	raw, err := os.ReadFile(filepath.Join(h.DataDir, setupCodeFile))
	if err != nil {
		h.t.Fatalf("setup: read the setup code: %v", err)
	}
	if code, body := h.post("/api/v1/setup", fmt.Sprintf(setupBody, "")); code != http.StatusBadRequest || !bytes.Contains(body, []byte("invalid_setup_code")) {
		h.t.Fatalf("setup without the setup code: %d %s; want 400 invalid_setup_code", code, body)
	}
	if code, body := h.post("/api/v1/setup", fmt.Sprintf(setupBody, strings.TrimSpace(string(raw)))); code/100 != 2 {
		h.t.Fatalf("setup: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(h.DataDir, setupCodeFile)); !errors.Is(err, os.ErrNotExist) {
		h.t.Fatalf("setup: the setup-code file is still there after setup: %v", err)
	}
	if code, body := h.post("/api/v1/auth/login", loginBody); code/100 != 2 {
		h.t.Fatalf("login: %d %s", code, body)
	}
}

// Same value as ingest.PrefixEnroll; repeated here so the black-box tests do
// not link the hub's ingest package.
const ingestPrefixEnroll = "ovp_enr_"

// EnrollToken creates an enrollment token and returns its plaintext.
func (h *Hub) EnrollToken() string {
	h.t.Helper()
	code, body := h.post("/api/v1/enroll-tokens", enrollTokenBody)
	if code/100 != 2 {
		h.t.Fatalf("create enroll token: %d %s", code, body)
	}
	// EnrollTokenCreated: {enroll_token, token, install}; the plaintext is in "token".
	var created struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &created); err != nil || !strings.HasPrefix(created.Token, ingestPrefixEnroll) {
		h.t.Fatalf("no enrollment token in the response: %v: %s", err, body)
	}
	return created.Token
}

// Upgrade asks the hub to push an agent upgrade and expects it to be accepted.
func (h *Hub) Upgrade(deviceID int64, version string) {
	h.t.Helper()
	code, body := h.post(fmt.Sprintf("/api/v1/devices/%d/upgrade", deviceID), `{"version":"`+version+`"}`)
	if code != http.StatusAccepted {
		h.t.Fatalf("upgrade to %s: %d %s", version, code, body)
	}
}

// OpenStream subscribes to the SSE stream as the admin and keeps reading
// until ctx is cancelled. The returned channel is closed when it ends.
func (h *Hub) OpenStream(ctx context.Context, topics string) <-chan struct{} {
	h.t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.URL+"/api/v1/stream?topics="+topics, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	streaming := &http.Client{Jar: h.client.Jar} // no timeout: the response never ends
	resp, err := streaming.Do(req)
	if err != nil {
		h.t.Fatalf("open stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		h.t.Fatalf("open stream: status %d", resp.StatusCode)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
	}()
	return done
}

// db opens the hub's SQLite file read-only on first use. The schema is fixed
// by the spec. It fails the test, so call it from the test goroutine only.
func (h *Hub) db() *sql.DB {
	h.t.Helper()
	h.dbMu.Lock()
	defer h.dbMu.Unlock() // also runs when Fatalf ends the goroutine
	if h.dbConn == nil {
		path := filepath.Join(h.DataDir, "ovp.db") // spec 19.2: config.DBPath()
		if _, err := os.Stat(path); err != nil {
			h.t.Fatalf("hub database: %v", err)
		}
		conn, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro&_pragma=busy_timeout(5000)")
		if err != nil {
			h.t.Fatalf("open hub database: %v", err)
		}
		h.dbConn = conn
	}
	return h.dbConn
}

type deviceRow struct {
	ID           int64
	AgentVersion string
	LastSeen     int64
}

// devices returns all device rows. A failing query fails the test, so an
// empty result always means "no rows". Call it from the test goroutine only
// (waitFor runs its condition there).
func (h *Hub) devices() []deviceRow {
	h.t.Helper()
	rows, err := h.db().Query(`SELECT id, agent_version, last_seen FROM devices ORDER BY id`)
	if err != nil {
		h.t.Fatalf("query devices: %v", err)
	}
	defer rows.Close()
	var out []deviceRow
	for rows.Next() {
		var d deviceRow
		if err := rows.Scan(&d.ID, &d.AgentVersion, &d.LastSeen); err != nil {
			h.t.Fatalf("scan devices: %v", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		h.t.Fatalf("query devices: %v", err)
	}
	return out
}

// sampleTimes returns the stored timestamps (Unix ms, ascending) of one
// unlabelled metric of a device. A failing query fails the test, so an empty
// result always means "no samples". Call it from the test goroutine only.
func (h *Hub) sampleTimes(deviceID int64, metric string) []int64 {
	h.t.Helper()
	rows, err := h.db().Query(`
		SELECT r.ts FROM samples_raw r
		JOIN series s ON s.id = r.series_id
		WHERE s.device_id = ? AND s.metric = ? AND s.label = ''
		ORDER BY r.ts`, deviceID, metric)
	if err != nil {
		h.t.Fatalf("query samples: %v", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var ts int64
		if err := rows.Scan(&ts); err != nil {
			h.t.Fatalf("scan samples: %v", err)
		}
		out = append(out, ts)
	}
	if err := rows.Err(); err != nil {
		h.t.Fatalf("query samples: %v", err)
	}
	return out
}

// -------------------------------------------------------------- agent ----

type Agent struct {
	t        *testing.T
	Dir      string
	StateDir string
	Exits    chan int // exit code of every run that ended by itself

	env []string
	log *logBuffer

	mu            sync.Mutex
	cmd           *exec.Cmd
	stopped       bool
	done          chan struct{}
	beforeRestart func(code int)
}

func NewAgent(t *testing.T, hub *Hub, src, enrollToken string) *Agent {
	t.Helper()
	dir := t.TempDir()
	a := &Agent{t: t, Dir: dir, StateDir: filepath.Join(dir, "state"), Exits: make(chan int, 16), log: &logBuffer{}}
	copyFile(t, src, a.exe())
	a.env = cleanEnv(
		"OVP_HUB="+hub.URL,
		"OVP_ENROLL_TOKEN="+enrollToken,
		"OVP_STATE_DIR="+a.StateDir,
		"OVP_NAME=e2e-device",
		"OVP_LOG_LEVEL=debug",
	)
	t.Cleanup(func() {
		a.Stop()
		if t.Failed() {
			t.Logf("---- agent log ----\n%s", a.log.String())
		}
	})
	return a
}

func (a *Agent) exe() string { return filepath.Join(a.Dir, exeName("ovp-agent")) }

// SetBeforeRestart installs a hook that runs after the agent exited with a
// restart code (10 or 11) and before the supervisor starts it again.
//
// The hook runs on the supervisor goroutine, not the test goroutine: it must
// not call t.Fatal, t.FailNow or anything that does (such as hub.devices or
// hub.sampleTimes); use t.Error or a channel instead. It must also return
// quickly, because Stop, and therefore the test's cleanup, waits for it.
// Hub.Kill is safe to call from it.
func (a *Agent) SetBeforeRestart(fn func(code int)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.beforeRestart = fn
}

// Start runs "ovp-agent run" under a minimal service manager: exit codes 10
// (restart after upgrade) and 11 (rolled back) lead to an immediate restart.
func (a *Agent) Start() {
	a.t.Helper()
	a.mu.Lock()
	a.stopped = false
	a.done = make(chan struct{})
	done := a.done
	a.mu.Unlock()
	started := make(chan error, 1)
	go a.supervise(done, started)
	if err := <-started; err != nil {
		a.t.Fatalf("start agent: %v", err)
	}
}

func (a *Agent) supervise(done chan struct{}, started chan<- error) {
	defer close(done)
	first := true
	for {
		a.mu.Lock()
		if a.stopped {
			a.mu.Unlock()
			if first {
				started <- nil
			}
			return
		}
		cmd, err := startCmd(func() *exec.Cmd {
			cmd := exec.Command(a.exe(), "run")
			cmd.Env = a.env
			cmd.Stdout, cmd.Stderr = a.log, a.log
			return cmd
		})
		if err == nil {
			a.cmd = cmd
		}
		a.mu.Unlock()
		if first {
			started <- err
			first = false
		}
		if err != nil {
			fmt.Fprintf(a.log, "supervisor: could not start the agent: %v\n", err)
			return
		}

		cmd.Wait()
		code := cmd.ProcessState.ExitCode()
		a.mu.Lock()
		a.cmd = nil
		stopped, hook := a.stopped, a.beforeRestart
		a.mu.Unlock()
		if stopped {
			return
		}
		fmt.Fprintf(a.log, "supervisor: agent exited with code %d\n", code)
		select {
		case a.Exits <- code:
		default:
		}
		if code != selfupdate.ExitRestart && code != selfupdate.ExitRolledBack {
			return
		}
		if hook != nil {
			hook(code)
		}
	}
}

func (a *Agent) Stop() {
	a.mu.Lock()
	a.stopped = true
	cmd, done := a.cmd, a.done
	a.mu.Unlock()
	if cmd != nil {
		cmd.Process.Kill()
	}
	if done != nil {
		<-done
	}
}

// Version returns the output of "<agent binary> version".
func (a *Agent) Version() string {
	a.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, a.exe(), "version").CombinedOutput()
	if err != nil {
		a.t.Fatalf("agent version: %v\n%s", err, out)
	}
	return string(out)
}

// startPair starts a hub and an agent 0.0.1 enrolled with a fresh token, and
// waits until the device has its first stored sample.
func startPair(t *testing.T) (*Hub, *Agent, deviceRow) {
	t.Helper()
	hub := NewHub(t)
	hub.Start()
	hub.Setup()
	agent := NewAgent(t, hub, bins.agentV1, hub.EnrollToken())
	agent.Start()

	var dev deviceRow
	waitFor(t, 60*time.Second, "the agent to enroll", func() bool {
		ds := hub.devices()
		if len(ds) != 1 || ds[0].LastSeen == 0 {
			return false
		}
		dev = ds[0]
		return true
	})
	waitFor(t, 60*time.Second, "the first stored sample", func() bool {
		return len(hub.sampleTimes(dev.ID, "mem.usage")) >= 1
	})
	return hub, agent, dev
}
