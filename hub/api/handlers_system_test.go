package api

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

func TestAboutNeverChecked(t *testing.T) {
	t.Setenv("OVP_INSTALL_TYPE", "")
	e := newEnv(t)
	rec := e.do(t, e.actor(t, auth.RoleViewer), "GET", "/api/v1/system/about", nil)
	wantStatus(t, rec, 200)
	got := decode[aboutJSON](t, rec)
	want := aboutJSON{
		Name: "OmniViewPlus", Version: meta.Version, Commit: meta.Commit, Built: meta.Date,
		RepoURL: "https://github.com/tsix2019/omniviewplus", IssuesURL: "https://github.com/tsix2019/omniviewplus/issues",
		SiteURL: "https://tsix2019.github.io/omniviewplus/", ContactEmail: "tsix2019@gmail.com", License: "Apache-2.0",
		InstallType: "binary", Update: updateJSON{Enabled: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("about = %+v\nwant    %+v", got, want)
	}
	if !strings.Contains(rec.Body.String(), `"checked_at":null,"latest":null,"available":false,"notes_url":null`) {
		t.Fatalf("never-checked update block = %s", rec.Body.String())
	}
}

func TestAboutWithUpdateInfo(t *testing.T) {
	t.Setenv("OVP_INSTALL_TYPE", "docker")
	oldVersion := meta.Version
	meta.Version = "0.1.0"
	t.Cleanup(func() { meta.Version = oldVersion })

	e := newEnv(t, func(c *config.Config) { c.Update.Check = false })
	ctx := context.Background()
	viewer := e.actor(t, auth.RoleViewer)
	set := func(latest string) updateJSON {
		e.st.SetSetting(ctx, "update.latest", latest)
		e.st.SetSetting(ctx, "update.checked_at", "1790000000000")
		e.st.SetSetting(ctx, "update.notes_url", "https://github.com/tsix2019/omniviewplus/releases/tag/v"+latest)
		rec := e.do(t, viewer, "GET", "/api/v1/system/about", nil)
		wantStatus(t, rec, 200)
		got := decode[aboutJSON](t, rec)
		if got.InstallType != "docker" || got.Version != meta.Version {
			t.Fatalf("about = %+v", got)
		}
		return got.Update
	}

	up := set("0.2.0")
	if up.Enabled || up.CheckedAt == nil || *up.CheckedAt != 1790000000000 || up.Latest == nil || *up.Latest != "0.2.0" || !up.Available ||
		up.NotesURL == nil || *up.NotesURL != "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0" {
		t.Fatalf("update = %+v", up)
	}
	if up := set("0.1.0"); up.Available {
		t.Fatal("available = true although latest equals the running version")
	}
	if up := set("0.0.9"); up.Available {
		t.Fatal("available = true although latest is older")
	}

	meta.Version = "dev" // development builds never claim an update
	if up := set("0.2.0"); up.Available {
		t.Fatal("available = true on a dev build")
	}
}

func TestBackups(t *testing.T) {
	e := newEnv(t)
	admin := e.actor(t, auth.RoleAdmin)

	rec := e.do(t, admin, "GET", "/api/v1/system/backups", nil)
	wantStatus(t, rec, 200)
	if l := decode[list[backupJSON]](t, rec); l.Items == nil || len(l.Items) != 0 {
		t.Fatalf("empty list = %+v", l)
	}

	rec = e.do(t, admin, "POST", "/api/v1/system/backups", nil)
	wantStatus(t, rec, 201)
	b := decode[backupJSON](t, rec)
	if !backupNameRe.MatchString(b.Name) || b.Size <= 0 || b.CreatedAt == 0 {
		t.Fatalf("backup = %+v", b)
	}
	// Default directory is <data_dir>/backups.
	onDisk, err := os.ReadFile(filepath.Join(e.dir, "backups", b.Name))
	if err != nil {
		t.Fatalf("backup file: %v", err)
	}
	e.wantAudit(t, "backup.create", "backup:"+b.Name, admin.name)

	// Files that are not backups are neither listed nor served.
	os.WriteFile(filepath.Join(e.dir, "backups", "notes.txt"), []byte("x"), 0o600)
	if l := decode[list[backupJSON]](t, e.do(t, admin, "GET", "/api/v1/system/backups", nil)); len(l.Items) != 1 || l.Items[0].Name != b.Name || l.Items[0].Size != b.Size {
		t.Fatalf("list = %+v", l)
	}

	rec = e.do(t, admin, "GET", "/api/v1/system/backups/"+b.Name, nil)
	wantStatus(t, rec, 200)
	if rec.Header().Get("Content-Type") != "application/octet-stream" ||
		rec.Header().Get("Content-Disposition") != `attachment; filename="`+b.Name+`"` ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("download headers = %v", rec.Header())
	}
	if rec.Body.String() != string(onDisk) {
		t.Fatal("downloaded bytes differ from the file on disk")
	}
	e.wantAudit(t, "backup.download", "backup:"+b.Name, admin.name)

	for _, name := range []string{"notes.txt", "ovp-20270115-030000.db", "..%2F..%2Fovp.db", "ovp-2027.db"} {
		wantError(t, e.do(t, admin, "GET", "/api/v1/system/backups/"+name, nil), 404, "not_found")
	}
}

func TestBackupsHonourConfiguredDir(t *testing.T) {
	custom := filepath.Join(t.TempDir(), "elsewhere")
	e := newEnv(t, func(c *config.Config) { c.Backup.Dir = custom })
	rec := e.do(t, e.actor(t, auth.RoleAdmin), "POST", "/api/v1/system/backups", nil)
	wantStatus(t, rec, 201)
	if _, err := os.Stat(filepath.Join(custom, decode[backupJSON](t, rec).Name)); err != nil {
		t.Fatalf("backup not written to backup.dir: %v", err)
	}
}

// spin waits (yielding, never sleeping) until cond is true or 5 s pass.
func spin(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		runtime.Gosched()
	}
}

func TestStreamRoute(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)

	// Rejections are ordinary JSON errors (and contract-checked by e.do).
	wantError(t, e.do(t, viewer, "GET", "/api/v1/stream", nil), 400, "bad_request")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/stream?topics=secrets", nil), 400, "bad_request")
	wantError(t, e.do(t, nil, "GET", "/api/v1/stream?topics=overview", nil), 401, "unauthorized")

	// The stream itself needs a real connection.
	// Registered before any stream is opened: cleanups run last-in-first-out,
	// so every stream is cancelled before Close waits for the connections.
	srv := httptest.NewServer(e.h)
	t.Cleanup(srv.Close)
	open := func(topics string) (*http.Response, *bufio.Reader, context.CancelFunc) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second) // a missing event fails the read instead of hanging
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/v1/stream?topics="+topics, nil)
		req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: viewer.cookie})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cancel(); resp.Body.Close() })
		return resp, bufio.NewReader(resp.Body), cancel
	}
	frame := func(rd *bufio.Reader) string {
		var lines []string
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				t.Fatalf("read stream: %v", err)
			}
			if line = strings.TrimRight(line, "\n"); line == "" {
				return strings.Join(lines, "\n")
			}
			lines = append(lines, line)
		}
	}

	resp, rd, cancel := open("overview,device:7")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream response = %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("security headers missing on the stream")
	}
	// The response head is the contract for this route: 200 text/event-stream.
	checkContract(t, "GET /api/v1/stream", resp.Request, resp.StatusCode, resp.Header, nil)
	if got := frame(rd); got != ": ok" {
		t.Fatalf("first frame = %q", got)
	}
	if !e.bus.HasSubscribers("device:7") {
		t.Fatal("the stream did not subscribe to device:7")
	}
	e.bus.Publish(stream.TopicOverview, "device.status", stream.StatusEvent{ID: 7, Online: true, LastSeen: 1})
	if got := frame(rd); got != "event: device.status\ndata: {\"id\":7,\"online\":true,\"last_seen\":1}" {
		t.Fatalf("frame = %q", got)
	}

	// Six streams per user; the seventh is refused; closing one frees a slot.
	for i := 0; i < stream.MaxStreamsPerUser-1; i++ {
		_, r, _ := open("alerts")
		frame(r)
	}
	over, _, _ := open("alerts")
	if over.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("7th stream status = %d; want 429", over.StatusCode)
	}
	cancel()
	spin(t, "the closed stream to free its slot", func() bool { return e.srv.sse.Active(viewer.id) == stream.MaxStreamsPerUser-1 })
	again, _, _ := open("alerts")
	if again.StatusCode != 200 {
		t.Fatalf("stream after release status = %d", again.StatusCode)
	}
	if n := e.auditCount(t); n != 0 {
		t.Fatalf("opening streams wrote %d audit entries", n)
	}
}

func TestBackupSameSecondConflict(t *testing.T) {
	e := newEnv(t)
	admin := e.actor(t, auth.RoleAdmin)
	wantStatus(t, e.do(t, admin, "POST", "/api/v1/system/backups", nil), 201)
	wantError(t, e.do(t, admin, "POST", "/api/v1/system/backups", nil), 409, "conflict")
}

func TestBackupDownloadRefusesSymlink(t *testing.T) {
	e := newEnv(t)
	admin := e.actor(t, auth.RoleAdmin)
	dir := filepath.Join(e.dir, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(target, []byte("secret"), 0o600)
	if err := os.Symlink(target, filepath.Join(dir, "ovp-20270115-030000.db")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	wantError(t, e.do(t, admin, "GET", "/api/v1/system/backups/ovp-20270115-030000.db", nil), 404, "not_found")
}

func TestBackupsRequireAdmin(t *testing.T) {
	e := newEnv(t)
	wantError(t, e.do(t, e.actor(t, auth.RoleOperator), "GET", "/api/v1/system/backups", nil), 403, "forbidden")
}
