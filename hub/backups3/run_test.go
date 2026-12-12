package backups3

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/maintenance"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func s3Settings(t *testing.T, e *hubtest.Env) map[string]string {
	t.Helper()
	kv, err := e.Store.SettingsByPrefix(context.Background(), "backup.s3.")
	if err != nil {
		t.Fatal(err)
	}
	return kv
}

func systemAudits(t *testing.T, e *hubtest.Env, action string) int {
	t.Helper()
	var n int
	if err := e.Store.Reader().QueryRow(
		`SELECT COUNT(*) FROM audit_log WHERE action = ? AND username = 'system' AND user_id IS NULL`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRun_Success(t *testing.T) {
	ctx := context.Background()
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 2)
	f.put("hub/ovp-20270227-030000.db", []byte("a"))
	f.put("hub/ovp-20270228-030000.db", []byte("b"))
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 4096)

	cl.Run(ctx, path, "ovp-20270301-120000.db", e.Store, e.Clock, quietLog())

	if got := f.keys(); len(got) != 2 || got[0] != "hub/ovp-20270228-030000.db" || got[1] != "hub/ovp-20270301-120000.db" {
		t.Fatalf("bucket after run = %v", got)
	}
	kv := s3Settings(t, e)
	if kv[KeyLastUploadAt] != strconv.FormatInt(e.Clock.Now().UnixMilli(), 10) ||
		kv[KeyLastObject] != "hub/ovp-20270301-120000.db" || kv[KeyLastError] != "" {
		t.Fatalf("settings = %v", kv)
	}
	if systemAudits(t, e, "backup.s3_upload_fail")+systemAudits(t, e, "backup.s3_prune_fail") != 0 {
		t.Fatal("failure audit rows after a successful run")
	}
}

func TestRun_UploadFailureIsLoggedAndAudited(t *testing.T) {
	ctx := context.Background()
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 2)
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 4096)

	// A previous success, so we can see that a failure does not overwrite it.
	cl.Run(ctx, path, "ovp-20270301-120000.db", e.Store, e.Clock, quietLog())
	firstUpload := s3Settings(t, e)[KeyLastUploadAt]

	f.deny(true, false)
	e.Clock.Advance(24 * time.Hour)
	var logged strings.Builder
	cl.Run(ctx, path, "ovp-20270302-120000.db", e.Store, e.Clock, slog.New(slog.NewTextHandler(&logged, nil)))

	if !strings.Contains(logged.String(), "level=ERROR") || !strings.Contains(logged.String(), "AccessDenied") {
		t.Fatalf("failure not logged as an error: %s", logged.String())
	}
	if n := systemAudits(t, e, "backup.s3_upload_fail"); n != 1 {
		t.Fatalf("backup.s3_upload_fail audit rows = %d, want 1", n)
	}
	var target, detail string
	if err := e.Store.Reader().QueryRow(`SELECT target, detail FROM audit_log WHERE action = 'backup.s3_upload_fail'`).Scan(&target, &detail); err != nil {
		t.Fatal(err)
	}
	if target != "ovp-20270302-120000.db" || !strings.Contains(detail, "AccessDenied") || strings.Contains(detail, "test-secret-key") {
		t.Fatalf("audit row = %q %q", target, detail)
	}
	kv := s3Settings(t, e)
	if !strings.Contains(kv[KeyLastError], "AccessDenied") || kv[KeyLastUploadAt] != firstUpload || kv[KeyLastObject] != "hub/ovp-20270301-120000.db" {
		t.Fatalf("settings after failure = %v", kv)
	}

	// The next success clears the error.
	f.deny(false, false)
	cl.Run(ctx, path, "ovp-20270302-120000.db", e.Store, e.Clock, quietLog())
	if kv := s3Settings(t, e); kv[KeyLastError] != "" || kv[KeyLastObject] != "hub/ovp-20270302-120000.db" {
		t.Fatalf("settings after recovery = %v", kv)
	}
}

func TestRun_PruneFailureIsAudited(t *testing.T) {
	ctx := context.Background()
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 1)
	f.put("hub/ovp-20270228-030000.db", []byte("b"))
	f.deny(false, true)
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)

	cl.Run(ctx, path, "ovp-20270301-120000.db", e.Store, e.Clock, quietLog())

	if n := systemAudits(t, e, "backup.s3_prune_fail"); n != 1 {
		t.Fatalf("backup.s3_prune_fail audit rows = %d, want 1", n)
	}
	kv := s3Settings(t, e)
	if kv[KeyLastObject] != "hub/ovp-20270301-120000.db" || !strings.HasPrefix(kv[KeyLastError], "prune: ") {
		t.Fatalf("settings = %v", kv)
	}
}

// TestRun_FailureTextIsScrubbed: whatever the server answers, the text stored
// for the status route and the audit row is one clean line without the
// credentials or the endpoint.
func TestRun_FailureTextIsScrubbed(t *testing.T) {
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 2)
	host := strings.TrimPrefix(f.srv.URL, "http://")
	f.setErrorMessage("denied for test-access-key with test-secret-key at " + f.srv.URL + "\n\x1b[31m\u202e" + strings.Repeat("x", 2000))
	f.deny(true, false)
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)

	cl.Run(context.Background(), path, "ovp-20270301-120000.db", e.Store, e.Clock, quietLog())

	var detail string
	if err := e.Store.Reader().QueryRow(`SELECT detail FROM audit_log WHERE action = 'backup.s3_upload_fail'`).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	last := s3Settings(t, e)[KeyLastError]
	for name, s := range map[string]string{"last_error": last, "audit detail": detail} {
		if l := leaked(s, "test-access-key", "test-secret-key", host); len(l) > 0 {
			t.Errorf("%s %q leaks %q", name, s, l)
		}
		if strings.ContainsAny(s, "\n\r\x1b\u202e") {
			t.Errorf("%s %q has control characters", name, s)
		}
	}
	if last == "" || len([]rune(last)) > maxErrorLen {
		t.Errorf("last_error has %d runes, want 1..%d", len([]rune(last)), maxErrorLen)
	}
}

// The whole chain: a failing S3 must leave the local backup untouched and successful.
func TestLocalBackupSurvivesUploadFailure(t *testing.T) {
	ctx := context.Background()
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 3)
	f.deny(true, false)

	done := make(chan struct{})
	maintenance.SetOffsite(func(ctx context.Context, info maintenance.BackupInfo, path string) {
		cl.Run(ctx, path, info.Name, e.Store, e.Clock, quietLog())
		close(done)
	})
	t.Cleanup(func() { maintenance.SetOffsite(nil) })

	dir := filepath.Join(t.TempDir(), "backups")
	info, err := maintenance.Backup(ctx, e.Store, dir, 7, e.Clock)
	if err != nil {
		t.Fatalf("the local backup must succeed although S3 is failing: %v", err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("the offsite hook did not finish")
	}
	if st, err := os.Stat(filepath.Join(dir, info.Name)); err != nil || st.Size() == 0 {
		t.Fatalf("local backup file missing or empty: %v", err)
	}
	if n := systemAudits(t, e, "backup.s3_upload_fail"); n != 1 {
		t.Fatalf("backup.s3_upload_fail audit rows = %d, want 1", n)
	}
	if len(f.keys()) != 0 {
		t.Fatalf("bucket = %v", f.keys())
	}
}

// runUploader starts u.Run and returns a stop function that cancels it and
// waits until it has returned (failing the test if it does not).
func runUploader(t *testing.T, u *Uploader) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { u.Run(ctx); close(done) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			select {
			case <-done:
			case <-time.After(30 * time.Second):
				t.Fatal("Uploader.Run did not return after its context ended")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

// waitFor polls cond until it holds, failing after a timeout. It waits on a
// ticker, not a fixed sleep.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for !cond() {
		select {
		case <-tick.C:
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// TestUploader_NewestPendingWins: uploads run one at a time; a backup that
// is still waiting when a newer one arrives is replaced by the newer one.
func TestUploader_NewestPendingWins(t *testing.T) {
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 5)
	u := NewUploader(cl, e.Store, e.Clock, quietLog())
	a, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)
	b, _ := writeBackupFile(t, "ovp-20270301-130000.db", 1024)

	// Nothing runs yet: the second backup replaces the first.
	u.Enqueue(a, "ovp-20270301-120000.db")
	u.Enqueue(b, "ovp-20270301-130000.db")
	runUploader(t, u)

	waitFor(t, "the upload", func() bool { return s3Settings(t, e)[KeyLastObject] == "hub/ovp-20270301-130000.db" })
	if got := f.keys(); len(got) != 1 || got[0] != "hub/ovp-20270301-130000.db" {
		t.Fatalf("bucket = %v, want only the newer backup", got)
	}
}

// TestUploader_StopsWithItsContext: shutdown cancels a running upload, Run
// returns, and the interrupted upload is recorded as a failure.
func TestUploader_StopsWithItsContext(t *testing.T) {
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 5)
	f.stallPuts()
	u := NewUploader(cl, e.Store, e.Clock, quietLog())
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)
	stop := runUploader(t, u)

	u.Enqueue(path, "ovp-20270301-120000.db")
	waitFor(t, "the stalled PUT", func() bool { return f.putsWaiting() > 0 })
	stop()

	if n := systemAudits(t, e, "backup.s3_upload_fail"); n != 1 {
		t.Fatalf("backup.s3_upload_fail audit rows = %d, want 1", n)
	}
	if s3Settings(t, e)[KeyLastError] == "" {
		t.Fatal("the interrupted upload left no error for the status route")
	}
}

// TestUploader_DropsPendingAtShutdown: a backup still queued when the
// worker's context ends is dropped with a log line, not uploaded, and no
// failure is audited or recorded for it. Either branch of Run's select may
// see the queued job first; both must drop it.
func TestUploader_DropsPendingAtShutdown(t *testing.T) {
	for i := range 20 {
		e := hubtest.New(t)
		f, cl := newFakeClient(t, "hub", 5)
		var logged strings.Builder
		u := NewUploader(cl, e.Store, e.Clock, slog.New(slog.NewTextHandler(&logged, nil)))
		path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		u.Enqueue(path, "ovp-20270301-120000.db")
		u.Run(ctx) // returns at once: the context has ended

		if n := systemAudits(t, e, "backup.s3_upload_fail"); n != 0 {
			t.Fatalf("run %d: backup.s3_upload_fail audit rows = %d, want 0", i, n)
		}
		if kv := s3Settings(t, e); kv[KeyLastError] != "" || kv[KeyLastObject] != "" {
			t.Fatalf("run %d: settings = %v", i, kv)
		}
		if len(f.keys()) != 0 {
			t.Fatalf("run %d: bucket = %v", i, f.keys())
		}
		if !strings.Contains(logged.String(), "dropped") || !strings.Contains(logged.String(), "ovp-20270301-120000.db") {
			t.Fatalf("run %d: no log line about the dropped upload: %s", i, logged.String())
		}
	}
}

// TestUploader_RunBound: one run (upload and prune) is bounded by runTimeout.
func TestUploader_RunBound(t *testing.T) {
	old := runTimeout
	runTimeout = 300 * time.Millisecond
	t.Cleanup(func() { runTimeout = old })

	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 5)
	f.stallPuts()
	u := NewUploader(cl, e.Store, e.Clock, quietLog())
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)
	runUploader(t, u)
	u.Enqueue(path, "ovp-20270301-120000.db")

	waitFor(t, "the bounded upload to fail", func() bool { return systemAudits(t, e, "backup.s3_upload_fail") == 1 })
}

type s3StatusBody struct {
	Configured   bool   `json:"configured"`
	Endpoint     string `json:"endpoint"`
	Region       string `json:"region"`
	Bucket       string `json:"bucket"`
	Prefix       string `json:"prefix"`
	Keep         int    `json:"keep"`
	LastUploadAt int64  `json:"last_upload_at"`
	LastObject   string `json:"last_object"`
	LastError    string `json:"last_error"`
}

func TestStatusRoute(t *testing.T) {
	ctx := context.Background()
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 3)
	cfg := Config{Endpoint: f.srv.URL, Region: "us-east-1", Bucket: f.bucket, Prefix: "hub",
		AccessKey: f.accessKey, SecretKey: "test-secret-key", Keep: 3}
	RegisterRoutes(e.Server, cfg, e.Store)

	// get reads the status with the role's token. Do checks every response
	// against openapi.yaml.
	get := func(role auth.Role) (s3StatusBody, *hubtest.Response) {
		resp := e.Do(role, http.MethodGet, "/api/v1/system/s3", nil)
		var body s3StatusBody
		if resp.Status == http.StatusOK {
			resp.JSON(&body)
		}
		return body, resp
	}

	// The read-scope admin token is enough.
	body, resp := get(hubtest.ReadOnly)
	if resp.Status != http.StatusOK || !body.Configured || body.Endpoint != f.srv.URL || body.Bucket != "backups" ||
		body.Prefix != "hub/" || body.Keep != 3 || body.LastUploadAt != 0 || body.LastObject != "" || body.LastError != "" {
		t.Fatalf("status before any upload = %d %+v", resp.Status, body)
	}
	if raw := string(resp.Body); strings.Contains(raw, "test-secret-key") || strings.Contains(raw, f.accessKey) {
		t.Fatalf("status leaks credentials: %s", raw)
	}

	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)
	cl.Run(ctx, path, "ovp-20270301-120000.db", e.Store, e.Clock, quietLog())
	body, _ = get(auth.RoleAdmin)
	if body.LastUploadAt != e.Clock.Now().UnixMilli() || body.LastObject != "hub/ovp-20270301-120000.db" {
		t.Fatalf("status after upload = %+v", body)
	}

	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator} {
		if _, resp := get(role); resp.Status != http.StatusForbidden {
			t.Fatalf("%s GET = %d, want 403", role, resp.Status)
		}
	}
	if _, resp := get(hubtest.Anonymous); resp.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous GET = %d, want 401", resp.Status)
	}
}

func TestStatusRoute_NotConfigured(t *testing.T) {
	e := hubtest.New(t)
	// Region and prefix alone do not turn S3 on, and are not shown.
	RegisterRoutes(e.Server, Config{Region: "eu-central-1", Prefix: "hub", Keep: 30}, e.Store)
	resp := e.Do(hubtest.ReadOnly, http.MethodGet, "/api/v1/system/s3", nil)
	var body s3StatusBody
	resp.JSON(&body)
	if resp.Status != http.StatusOK || body.Configured || body.Endpoint != "" || body.Bucket != "" ||
		body.Region != "" || body.Prefix != "" || body.Keep != 30 {
		t.Fatalf("unconfigured status = %d %+v", resp.Status, body)
	}
}

// TestStatusRoute_EndpointRedacted: the endpoint is shown as scheme and host
// only, whatever was configured.
func TestStatusRoute_EndpointRedacted(t *testing.T) {
	e := hubtest.New(t)
	RegisterRoutes(e.Server, Config{Endpoint: "https://AKIAUSERINFO:SECRETUSERINFO@s3.example.com/x?y=1", Bucket: "b", Keep: 3}, e.Store)
	resp := e.Do(hubtest.ReadOnly, http.MethodGet, "/api/v1/system/s3", nil)
	var body s3StatusBody
	resp.JSON(&body)
	if resp.Status != http.StatusOK || body.Endpoint != "https://s3.example.com" || strings.Contains(string(resp.Body), "USERINFO") {
		t.Fatalf("status = %d %s", resp.Status, resp.Body)
	}
}
