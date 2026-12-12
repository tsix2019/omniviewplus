package backups3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseEndpoint(t *testing.T) {
	ok := []struct {
		in     string
		host   string
		secure bool
	}{
		{"https://s3.example.com", "s3.example.com", true},
		{"https://s3.example.com/", "s3.example.com", true},
		{"HTTPS://s3.example.com:8443", "s3.example.com:8443", true},
		{"s3.eu-central-1.amazonaws.com", "s3.eu-central-1.amazonaws.com", true},
		{" minio.lan:9000 ", "minio.lan:9000", true},
		{"https://192.168.1.10:9000", "192.168.1.10:9000", true},
		// Plain http only for loopback hosts (as decision D22 for OIDC issuers).
		{"http://127.0.0.1:9000", "127.0.0.1:9000", false},
		{"http://localhost:9000", "localhost:9000", false},
		{"http://[::1]:9000", "[::1]:9000", false},
	}
	for _, c := range ok {
		host, secure, err := parseEndpoint(c.in, false)
		if err != nil || host != c.host || secure != c.secure {
			t.Errorf("parseEndpoint(%q) = %q, %v, %v; want %q, %v", c.in, host, secure, err, c.host, c.secure)
		}
		// The http opt-in changes nothing for these.
		if host2, secure2, err := parseEndpoint(c.in, true); err != nil || host2 != c.host || secure2 != c.secure {
			t.Errorf("parseEndpoint(%q, allowHTTP) = %q, %v, %v", c.in, host2, secure2, err)
		}
	}
	for _, bad := range []string{
		"", "ftp://s3.example.com", "https://s3.example.com/bucket", "https://s3.example.com?x=1",
		"https://s3.example.com?", "https://s3.example.com#frag", "https://key:secret@s3.example.com",
		"https://", "https://:9000", "s3.example.com/bucket",
		"http://192.168.1.10:9000", "http://minio.lan:9000", "http://s3.example.com",
		"https://169.254.169.254", "http://169.254.169.254", "169.254.170.2:80", "https://[fd00:ec2::254]",
		"https://[::ffff:169.254.169.254]",
	} {
		if _, _, err := parseEndpoint(bad, false); err == nil {
			t.Errorf("parseEndpoint(%q) accepted", bad)
		}
	}

	// With the explicit opt-in (decision D27), plain http to any host is
	// accepted; everything else is still refused.
	for in, host := range map[string]string{
		"http://192.168.1.10:9000": "192.168.1.10:9000",
		"http://minio.lan:9000":    "minio.lan:9000",
		"HTTP://s3.example.com":    "s3.example.com",
	} {
		if h, secure, err := parseEndpoint(in, true); err != nil || h != host || secure {
			t.Errorf("parseEndpoint(%q, allowHTTP) = %q, %v, %v; want %q, false", in, h, secure, err, host)
		}
	}
	for _, bad := range []string{
		"ftp://s3.example.com", "http://169.254.169.254", "http://[fd00:ec2::254]", "http://key:secret@minio.lan",
		"http://minio.lan/bucket", "http://",
	} {
		if _, _, err := parseEndpoint(bad, true); err == nil {
			t.Errorf("parseEndpoint(%q, allowHTTP) accepted", bad)
		}
	}
}

func TestConfig(t *testing.T) {
	if (Config{}).Enabled() {
		t.Error("empty config is enabled")
	}
	if !(Config{Bucket: "b"}).Enabled() || !(Config{Endpoint: "e"}).Enabled() {
		t.Error("a partly filled config must count as enabled so that Validate reports what is missing")
	}
	good := Config{Endpoint: "https://s3.example.com", Bucket: "b", AccessKey: "a", SecretKey: "s", Keep: 30}
	if err := good.Validate(); err != nil {
		t.Fatalf("good config rejected: %v", err)
	}
	for name, mut := range map[string]func(*Config){
		"no endpoint": func(c *Config) { c.Endpoint = "" },
		"no bucket":   func(c *Config) { c.Bucket = "" },
		"no access":   func(c *Config) { c.AccessKey = "" },
		"no secret":   func(c *Config) { c.SecretKey = "" },
		"keep zero":   func(c *Config) { c.Keep = 0 },
		"http lan":    func(c *Config) { c.Endpoint = "http://10.0.0.5:9000" },
	} {
		c := good
		mut(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := New(c, nil); err == nil {
			t.Errorf("%s: New accepted", name)
		}
	}

	// Plain http to a LAN host needs the explicit opt-in (decision D27).
	lan := good
	lan.Endpoint = "http://10.0.0.5:9000"
	lan.AllowHTTP = true
	if err := lan.Validate(); err != nil {
		t.Errorf("http lan with AllowHTTP: %v", err)
	}
	if _, err := New(lan, nil); err != nil {
		t.Errorf("http lan with AllowHTTP: New: %v", err)
	}
	lan.AllowHTTP = false
	if err := lan.Validate(); err == nil || !strings.Contains(err.Error(), "s3_allow_http") {
		t.Errorf("http lan without AllowHTTP: err = %v, want a hint at s3_allow_http", err)
	}
}

func TestObjectKey(t *testing.T) {
	for prefix, want := range map[string]string{
		"":         "ovp-20270301-120000.db",
		"hub":      "hub/ovp-20270301-120000.db",
		"/hub/a/":  "hub/a/ovp-20270301-120000.db",
		"  hub/  ": "hub/ovp-20270301-120000.db",
		"///":      "ovp-20270301-120000.db",
	} {
		_, cl := newFakeClient(t, prefix, 3)
		if got := cl.ObjectKey("ovp-20270301-120000.db"); got != want {
			t.Errorf("prefix %q: key = %q, want %q", prefix, got, want)
		}
	}
}

func writeBackupFile(t *testing.T, name string, size int) (string, []byte) {
	t.Helper()
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i*31 + i/251)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, data
}

func TestUploadThenPrune(t *testing.T) {
	ctx := context.Background()
	f, cl := newFakeClient(t, "hub/", 3)
	for _, k := range []string{
		"hub/ovp-20270225-030000.db",
		"hub/ovp-20270226-030000.db",
		"hub/ovp-20270227-030000.db",
		"hub/ovp-20270228-030000.db",
		"hub/notes.txt",                  // not a backup: never touched
		"hub/ovp-manual.db",              // not the backup name format: never touched
		"hub/old/ovp-20200101-000000.db", // nested: never touched
		"other/ovp-20200101-000000.db",   // other prefix: never touched
	} {
		f.put(k, []byte("old"))
	}

	// 200 KiB spans several 64 KiB signed chunks.
	path, data := writeBackupFile(t, "ovp-20270301-120000.db", 200<<10)
	if err := cl.Upload(ctx, path, "ovp-20270301-120000.db"); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	got, ok := f.get("hub/ovp-20270301-120000.db")
	if !ok || !bytes.Equal(got, data) {
		t.Fatalf("stored object differs from the local file (present=%v, %d bytes, want %d)", ok, len(got), len(data))
	}

	removed, err := cl.Prune(ctx, "ovp-20270301-120000.db")
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if want := []string{"ovp-20270226-030000.db", "ovp-20270225-030000.db"}; !reflect.DeepEqual(removed, want) {
		t.Fatalf("removed = %v, want %v", removed, want)
	}
	wantKeys := []string{
		"hub/notes.txt",
		"hub/old/ovp-20200101-000000.db",
		"hub/ovp-20270227-030000.db",
		"hub/ovp-20270228-030000.db",
		"hub/ovp-20270301-120000.db",
		"hub/ovp-manual.db",
		"other/ovp-20200101-000000.db",
	}
	if got := f.keys(); !reflect.DeepEqual(got, wantKeys) {
		t.Fatalf("keys after prune = %v\nwant %v", got, wantKeys)
	}

	// Nothing more to remove.
	if removed, err := cl.Prune(ctx, "ovp-20270301-120000.db"); err != nil || len(removed) != 0 {
		t.Fatalf("second Prune = %v, %v", removed, err)
	}
}

func TestUpload_NoPrefix(t *testing.T) {
	f, cl := newFakeClient(t, "", 30)
	path, data := writeBackupFile(t, "ovp-20270301-120000.db", 1024)
	if err := cl.Upload(context.Background(), path, "ovp-20270301-120000.db"); err != nil {
		t.Fatal(err)
	}
	if got, ok := f.get("ovp-20270301-120000.db"); !ok || !bytes.Equal(got, data) {
		t.Fatal("object not stored at the bucket root")
	}
}

func TestUpload_Errors(t *testing.T) {
	ctx := context.Background()
	f, cl := newFakeClient(t, "hub/", 3)
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)

	if err := cl.Upload(ctx, path, "../../etc/passwd"); err == nil {
		t.Fatal("unexpected object name accepted")
	}
	if err := cl.Upload(ctx, filepath.Join(t.TempDir(), "missing.db"), "ovp-20270301-120000.db"); err == nil {
		t.Fatal("missing local file accepted")
	}
	if err := cl.Upload(ctx, t.TempDir(), "ovp-20270301-120000.db"); err == nil {
		t.Fatal("a directory accepted as the local file")
	}
	f.deny(true, false)
	err := cl.Upload(ctx, path, "ovp-20270301-120000.db")
	if err == nil || !strings.Contains(err.Error(), "AccessDenied") {
		t.Fatalf("denied upload: err = %v, want AccessDenied", err)
	}
	if len(f.keys()) != 0 {
		t.Fatalf("objects after failed uploads: %v", f.keys())
	}
}

func TestPrune_DeleteDenied(t *testing.T) {
	f, cl := newFakeClient(t, "hub/", 1)
	f.put("hub/ovp-20270227-030000.db", []byte("a"))
	f.put("hub/ovp-20270228-030000.db", []byte("b"))
	f.deny(false, true)
	removed, err := cl.Prune(context.Background(), "")
	if err == nil || len(removed) != 0 {
		t.Fatalf("Prune with denied delete = %v, %v; want an error and nothing removed", removed, err)
	}
	if len(f.keys()) != 2 {
		t.Fatalf("keys = %v", f.keys())
	}
}

// TestPrune_HostileListing feeds the client a listing that ignores the
// requested prefix and contains look-alike, traversal, nested and duplicate
// keys. Only real backups directly under the prefix may ever be deleted, and
// a duplicate must not count twice towards Keep.
func TestPrune_HostileListing(t *testing.T) {
	hostile := []string{
		"ovp-backups-evil/ovp-20200101-000000.db", // prefix look-alike
		"ovp-backupsovp-20200101-000000.db",       // prefix without its slash
		"OVP-BACKUPS/ovp-20200101-000000.db",      // case variant
		"ovp-20200101-000000.db",                  // bucket root
		"/ovp-20200101-000000.db",
		"other/ovp-20200101-000000.db",
		"../ovp-20200101-000000.db",
		"ovp-backups/../ovp-20200101-000000.db",
		"ovp-backups/../../ovp-20200101-000000.db",
		"ovp-backups/./ovp-20200101-000000.db",
		"ovp-backups//ovp-20200101-000000.db",
		"ovp-backups/",  // the prefix itself
		"ovp-backups",   // the prefix without its slash
		"",              // empty key
		"ovp-backups/.", // dot entries
		"ovp-backups/..",
		"ovp-backups/sub/ovp-20200101-000000.db",
		"ovp-backups/ovp-20200101-000000.db/",
		"ovp-backups/ovp-20200101-000000.db/..",
		"ovp-backups/ovp-20200101-000000.db.tmp",
		"ovp-backups/ovp-20200101-000000.db\n",
		"ovp-backups/ovp-20200101-000000.db\x00",
		"ovp-backups/ovp-2020０101-000000.db", // a fullwidth digit
		"ovp-backups/ovp-20200101-000000.DB",
		"ovp-backups\\ovp-20200101-000000.db",
		// The newest real backup, listed again: must not push the other out of Keep.
		"ovp-backups/ovp-20270228-030000.db",
		"ovp-backups/ovp-20270228-030000.db",
	}

	f, cl := newFakeClient(t, "ovp-backups/", 2)
	f.put("ovp-backups/ovp-20270226-030000.db", []byte("a"))
	f.put("ovp-backups/ovp-20270227-030000.db", []byte("b"))
	f.put("ovp-backups/ovp-20270228-030000.db", []byte("c"))
	f.addListKeys(hostile...)

	removed, err := cl.Prune(context.Background(), "")
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if want := []string{"ovp-20270226-030000.db"}; !reflect.DeepEqual(removed, want) {
		t.Fatalf("removed = %v, want %v", removed, want)
	}
	if got, want := f.deleted(), []string{"ovp-backups/ovp-20270226-030000.db"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("DELETE requests = %q, want %q", got, want)
	}

	// With no prefix, only top-level backup names are candidates.
	f2, cl2 := newFakeClient(t, "", 1)
	f2.put("ovp-20270227-030000.db", []byte("a"))
	f2.put("ovp-20270228-030000.db", []byte("b"))
	f2.addListKeys(hostile...)
	removed, err = cl2.Prune(context.Background(), "")
	if err != nil {
		t.Fatalf("Prune without prefix: %v", err)
	}
	// "ovp-20200101-000000.db" in the hostile list is a well-formed root
	// backup name, so it counts as an (old) backup and is removed with 0227.
	if want := []string{"ovp-20270227-030000.db", "ovp-20200101-000000.db"}; !reflect.DeepEqual(removed, want) {
		t.Fatalf("removed without prefix = %v, want %v", removed, want)
	}
	if got, want := f2.deleted(), []string{"ovp-20270227-030000.db", "ovp-20200101-000000.db"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("DELETE requests without prefix = %q, want %q", got, want)
	}
}

func TestPrune_TooManyObjects(t *testing.T) {
	old := maxListedObjects
	maxListedObjects = 5
	t.Cleanup(func() { maxListedObjects = old })

	f, cl := newFakeClient(t, "hub/", 1)
	for i := range 6 {
		f.put(fmt.Sprintf("hub/ovp-202701%02d-030000.db", i+1), []byte("x"))
	}
	removed, err := cl.Prune(context.Background(), "")
	if err == nil || len(removed) != 0 || len(f.deleted()) != 0 {
		t.Fatalf("Prune over the listing bound = %v, %v (deleted %v); want an error and no deletes", removed, err, f.deleted())
	}
}

// leaked returns the forms of secrets (raw, query- and path-escaped) found in msg.
func leaked(msg string, secrets ...string) []string {
	var out []string
	for _, s := range secrets {
		for _, form := range []string{s, url.QueryEscape(s), url.PathEscape(s)} {
			if strings.Contains(msg, form) {
				out = append(out, form)
			}
		}
	}
	return out
}

func TestErrors_NeverCarryCredentials(t *testing.T) {
	const access, secret = "test-access-key", "s3cr3t/with+chars=="
	f := newFakeS3(t)
	host := strings.TrimPrefix(f.srv.URL, "http://")
	cl, err := New(Config{
		Endpoint: f.srv.URL, Region: "us-east-1", Bucket: f.bucket, Prefix: "hub",
		AccessKey: access, SecretKey: secret, Keep: 1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// A server that echoes the credentials and the endpoint in its message,
	// with a line break and a control character splitting the secret.
	f.setErrorMessage("denied for " + access + " using s3cr3t/with\t+chars== and " + url.QueryEscape(secret) +
		" at http://" + host + "/backups\nsecond line\x1b[31m")
	f.deny(true, true)
	f.put("hub/ovp-20270227-030000.db", []byte("a"))
	f.put("hub/ovp-20270228-030000.db", []byte("b"))

	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)
	upErr := cl.Upload(context.Background(), path, "ovp-20270301-120000.db")
	_, pruneErr := cl.Prune(context.Background(), "")

	// A transport error names the URL, and so the endpoint.
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	cl2, err := New(Config{
		Endpoint: deadURL, Region: "us-east-1", Bucket: "backups", AccessKey: access, SecretKey: secret, Keep: 1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dialErr := cl2.Upload(ctx, path, "ovp-20270301-120000.db")

	for name, e := range map[string]error{"upload": upErr, "prune": pruneErr, "dial": dialErr} {
		if e == nil {
			t.Fatalf("%s: no error", name)
		}
		msg := e.Error()
		if l := leaked(msg, access, secret, host, strings.TrimPrefix(deadURL, "http://")); len(l) > 0 {
			t.Errorf("%s error %q leaks %q", name, msg, l)
		}
		if strings.ContainsAny(msg, "\n\r\x1b\x01") {
			t.Errorf("%s error %q has control characters", name, msg)
		}
	}
	for name, e := range map[string]error{"upload": upErr, "prune": pruneErr} {
		if !strings.Contains(e.Error(), "AccessDenied") {
			t.Errorf("%s error %q lost the S3 error code", name, e)
		}
	}
}

func TestConfig_NeverPrintsCredentials(t *testing.T) {
	c := Config{
		Endpoint: "https://s3.example.com", Region: "eu", Bucket: "b", Prefix: "hub",
		AccessKey: "AKIAEXAMPLEACCESS", SecretKey: "wJalrEXAMPLESECRET", Keep: 7,
	}
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("s3", "cfg", c)
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("s3", "cfg", c)
	out := fmt.Sprintf("%v %+v %#v %s %v %+v", c, c, c, c, &c, []Config{c}) + buf.String()
	if l := leaked(out, c.AccessKey, c.SecretKey); len(l) > 0 {
		t.Fatalf("credentials printed: %q in %s", l, out)
	}
	if !strings.Contains(out, "s3.example.com") || !strings.Contains(out, "hub") {
		t.Fatalf("non-secret fields missing: %s", out)
	}

	// A validation error must not repeat user info written into the endpoint.
	c.Endpoint = "https://AKIAUSERINFO:SECRETUSERINFO@s3.example.com"
	err := c.Validate()
	if err == nil {
		t.Fatal("endpoint with user info accepted")
	}
	if l := leaked(err.Error(), "AKIAUSERINFO", "SECRETUSERINFO"); len(l) > 0 {
		t.Fatalf("validation error %q leaks %q", err, l)
	}
	// Nor does printing such a config: the endpoint is printed redacted.
	buf.Reset()
	slog.New(slog.NewTextHandler(&buf, nil)).Info("s3", "cfg", c)
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("s3", "cfg", c)
	out = fmt.Sprintf("%v %+v %#v %s %v %+v", c, c, c, c, &c, []Config{c}) + buf.String()
	if l := leaked(out, "AKIAUSERINFO", "SECRETUSERINFO", c.AccessKey, c.SecretKey); len(l) > 0 {
		t.Fatalf("user info printed: %q in %s", l, out)
	}
	if !strings.Contains(out, "s3.example.com") {
		t.Fatalf("endpoint host missing: %s", out)
	}
}

func TestTransport_RefusesCloudMetadataAtDialTime(t *testing.T) {
	tr, err := newTransport(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"169.254.169.254:443", "169.254.170.2:80", "[fd00:ec2::254]:443", "[::ffff:169.254.169.254]:443"} {
		_, err := tr.DialContext(context.Background(), "tcp", addr)
		if !errors.Is(err, errMetadataAddr) {
			t.Errorf("dial %s: err = %v, want errMetadataAddr", addr, err)
		}
	}
	// Ordinary addresses still connect.
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	conn, err := tr.DialContext(context.Background(), "tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("dial loopback: %v", err)
	}
	conn.Close()
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	f, cl := newFakeClient(t, "hub/", 1)
	f.redirect(target.URL)
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := cl.Upload(ctx, path, "ovp-20270301-120000.db"); err == nil {
		t.Error("Upload succeeded through a redirect")
	}
	if _, err := cl.Prune(ctx, ""); err == nil {
		t.Error("Prune succeeded through a redirect")
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("the redirect target received %d requests", n)
	}
}

func TestUpload_SizeBound(t *testing.T) {
	old := maxUploadBytes
	maxUploadBytes = 1000
	t.Cleanup(func() { maxUploadBytes = old })

	f, cl := newFakeClient(t, "hub/", 1)
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1001)
	if err := cl.Upload(context.Background(), path, "ovp-20270301-120000.db"); err == nil {
		t.Fatal("file over the size bound accepted")
	}
	if len(f.keys()) != 0 {
		t.Fatalf("objects = %v", f.keys())
	}
}

func TestUpload_TimeBound(t *testing.T) {
	old := uploadTimeout
	uploadTimeout = 300 * time.Millisecond
	t.Cleanup(func() { uploadTimeout = old })

	f, cl := newFakeClient(t, "hub/", 1)
	f.stallPuts()
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)
	done := make(chan error, 1)
	go func() { done <- cl.Upload(context.Background(), path, "ovp-20270301-120000.db") }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("stalled upload: err = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("stalled upload did not time out")
	}
}

// TestUpload_Multipart covers the path minio-go takes above 16 MiB: initiate,
// parallel part uploads streamed from the file, complete.
func TestUpload_Multipart(t *testing.T) {
	f, cl := newFakeClient(t, "hub/", 1)
	path, data := writeBackupFile(t, "ovp-20270301-120000.db", 17<<20)
	if err := cl.Upload(context.Background(), path, "ovp-20270301-120000.db"); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if f.partCount() < 2 {
		t.Fatalf("part uploads = %d, want a multipart upload", f.partCount())
	}
	got, ok := f.get("hub/ovp-20270301-120000.db")
	if !ok || !bytes.Equal(got, data) {
		t.Fatalf("stored object differs from the local file (present=%v, %d bytes, want %d)", ok, len(got), len(data))
	}
}

// TestUpload_MultipartAbortedOnFailure: when a part fails, the multipart
// upload is aborted (DELETE ?uploadId), so no orphaned parts stay billed in
// the bucket, and nothing is stored.
func TestUpload_MultipartAbortedOnFailure(t *testing.T) {
	f, cl := newFakeClient(t, "hub/", 1)
	f.failPartUploads()
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 17<<20)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := cl.Upload(ctx, path, "ovp-20270301-120000.db"); err == nil {
		t.Fatal("Upload succeeded although every part failed")
	}
	if got := f.aborted(); len(got) != 1 || got[0] != "upload-1" {
		t.Fatalf("abort requests = %q, want [upload-1]", got)
	}
	if len(f.keys()) != 0 {
		t.Fatalf("objects = %v", f.keys())
	}
}

// TestUpload_RefusesNonRegularFiles: the local path must be a regular file
// itself, not a symbolic link to one.
func TestUpload_RefusesNonRegularFiles(t *testing.T) {
	f, cl := newFakeClient(t, "hub/", 1)
	target, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)
	link := filepath.Join(t.TempDir(), "ovp-20270301-120000.db")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable here: %v", err)
	}
	if err := cl.Upload(context.Background(), link, "ovp-20270301-120000.db"); err == nil {
		t.Fatal("a symbolic link accepted as the local file")
	}
	if len(f.keys()) != 0 {
		t.Fatalf("objects = %v", f.keys())
	}
}

// TestPrune_NeverRemovesTheFreshUpload: an object named in the future (a
// clock that was wrong once, or a planted name) must not push the backup that
// was just uploaded out of Keep.
func TestPrune_NeverRemovesTheFreshUpload(t *testing.T) {
	ctx := context.Background()
	f, cl := newFakeClient(t, "hub/", 1)
	f.put("hub/ovp-20990101-000000.db", []byte("future"))
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)
	if err := cl.Upload(ctx, path, "ovp-20270301-120000.db"); err != nil {
		t.Fatal(err)
	}
	removed, err := cl.Prune(ctx, "ovp-20270301-120000.db")
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if len(removed) != 0 || len(f.deleted()) != 0 {
		t.Fatalf("removed = %v, DELETE requests = %v; the fresh upload must stay", removed, f.deleted())
	}
	if _, ok := f.get("hub/ovp-20270301-120000.db"); !ok {
		t.Fatal("the fresh upload is gone")
	}
}

// TestPrune_OrdersByParsedTime: names are ordered by the time they encode,
// and a name that matches the pattern but is not a valid time is never
// touched (as phase-1 ListBackups skips it).
func TestPrune_OrdersByParsedTime(t *testing.T) {
	f, cl := newFakeClient(t, "hub/", 1)
	f.put("hub/ovp-20270227-030000.db", []byte("a"))
	f.put("hub/ovp-20270228-030000.db", []byte("b"))
	f.put("hub/ovp-20271399-999999.db", []byte("not a time"))
	removed, err := cl.Prune(context.Background(), "")
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if want := []string{"ovp-20270227-030000.db"}; !reflect.DeepEqual(removed, want) {
		t.Fatalf("removed = %v, want %v", removed, want)
	}
	if _, ok := f.get("hub/ovp-20271399-999999.db"); !ok {
		t.Fatal("a name with an invalid time was deleted")
	}
}

// TestConfig_PartlySet: settings without endpoint and bucket leave S3 off;
// PartlySet tells serve to warn about it.
func TestConfig_PartlySet(t *testing.T) {
	for _, c := range []Config{{AccessKey: "a"}, {SecretKey: "s"}, {Region: "eu"}, {Prefix: "hub"}} {
		c.Keep = 30
		if c.Enabled() || !c.PartlySet() {
			t.Errorf("%v: Enabled = %v, PartlySet = %v; want false, true", c, c.Enabled(), c.PartlySet())
		}
	}
	for _, c := range []Config{{Keep: 30}, {Endpoint: "https://s3.example.com", AccessKey: "a"}, {Bucket: "b", SecretKey: "s"}} {
		if c.PartlySet() {
			t.Errorf("%v: PartlySet = true", c)
		}
	}
}

// TestConfig_PlainHTTPRemote: true only for an http endpoint on a host that
// is not loopback, the case s3_allow_http exists for.
func TestConfig_PlainHTTPRemote(t *testing.T) {
	for ep, want := range map[string]bool{
		"http://10.0.0.5:9000":  true,
		"HTTP://minio.lan":      true,
		"http://127.0.0.1:9000": false,
		"http://localhost:9000": false,
		"http://[::1]:9000":     false,
		"https://10.0.0.5:9000": false,
		"minio.lan:9000":        false,
		"":                      false,
		"http://u:p@[":          false,
	} {
		if got := (Config{Endpoint: ep}).PlainHTTPRemote(); got != want {
			t.Errorf("PlainHTTPRemote(%q) = %v, want %v", ep, got, want)
		}
	}
}
