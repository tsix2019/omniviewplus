package upgrade

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type fixture struct {
	t       *testing.T
	srv     *httptest.Server
	payload []byte
	hits    atomic.Int32
	dir     string
	clk     *clock.Fake
	g       *Upgrader
	exits   chan int

	replacedData    string // content of the file handed to Replace
	replacedVersion string
	replaceErr      error
	pending         bool
	notFound        string // a /dl/ path the hub answers 404 for
	paths           []string
	confirmed       atomic.Int32
	rolledBack      atomic.Int32

	seed string // release key seed once useReleaseKey was called
}

// newFixture builds an Upgrader with the placeholder release key of a
// development build, whatever key this build embeds; useReleaseKey switches
// to a real one.
func newFixture(t *testing.T, mod func(o *Options)) *fixture {
	placeholderKey(t)
	f := &fixture{
		t:       t,
		payload: []byte("pretend this is the new ovp-agent binary"),
		dir:     t.TempDir(),
		clk:     clock.NewFake(time.Unix(1_800_000_000, 0)),
		exits:   make(chan int, 4),
	}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		f.paths = append(f.paths, r.URL.Path)
		if !strings.HasPrefix(r.URL.Path, "/dl/ovp-agent_") || r.URL.Path == f.notFound {
			http.NotFound(w, r)
			return
		}
		w.Write(f.payload)
	}))
	t.Cleanup(f.srv.Close)

	o := Options{
		HubURL:         f.srv.URL,
		InstallType:    "binary",
		UpdateCheck:    true,
		CurrentVersion: "0.1.0",
		Clock:          f.clk,
		Log:            slog.New(slog.DiscardHandler),
		Exit:           func(code int) { f.exits <- code },
	}
	if mod != nil {
		mod(&o)
	}
	g, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(f.dir, "ovp-agent")
	g.executable = func() (string, error) { return exe, nil }
	g.goos, g.goarch = "linux", "amd64"
	g.replace = func(newPath, wantVersion string) error {
		if filepath.Dir(newPath) != f.dir {
			t.Errorf("the download was written to %s, want the executable's directory %s", newPath, f.dir)
		}
		b, err := os.ReadFile(newPath)
		if err != nil {
			t.Errorf("Replace got an unreadable file: %v", err)
		}
		f.replacedData, f.replacedVersion = string(b), wantVersion
		if f.replaceErr != nil {
			return f.replaceErr
		}
		return os.Remove(newPath) // the real Replace renames the file away
	}
	g.pending = func() bool { return f.pending }
	g.confirm = func() error { f.confirmed.Add(1); return nil }
	g.rollback = func() error { f.rolledBack.Add(1); return nil }
	f.g = g
	return f
}

// useReleaseKey gives the agent a real release key, as in a release build:
// msg then attaches a SHA256SUMS signed with it that lists the payload.
func (f *fixture) useReleaseKey() { f.seed = testReleaseKey(f.t) }

// msg builds a correct Upgrade message for the fixture's payload.
func (f *fixture) msg(version string) *ovpv1.Upgrade {
	sum := sha256.Sum256(f.payload)
	u := &ovpv1.Upgrade{
		Version: version,
		Url:     f.srv.URL + "/dl/ovp-agent_" + version + "_linux_amd64",
		Sha256:  hex.EncodeToString(sum[:]),
		Size:    uint64(len(f.payload)),
	}
	if f.seed != "" {
		u.Sums = []byte(hexSum([]byte("archive")) + "  ovp-agent_" + version + "_linux_amd64.tar.gz\n" +
			u.Sha256 + "  ovp-agent_" + version + "_linux_amd64\n")
		u.SumsSig = sign(f.t, f.seed, u.Sums)
	}
	return u
}

// leftovers lists what remains in the executable's directory.
func (f *fixture) leftovers() []string {
	f.t.Helper()
	entries, err := os.ReadDir(f.dir)
	if err != nil {
		f.t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (f *fixture) wantNoExit() {
	f.t.Helper()
	select {
	case code := <-f.exits:
		f.t.Errorf("unexpected Exit(%d)", code)
	default:
	}
}

func (f *fixture) wantFailure(u *ovpv1.Upgrade, fragment string) {
	f.t.Helper()
	res := f.g.Handle(context.Background(), u)
	if res == nil || res.Ok || !strings.Contains(res.Error, fragment) || res.Version != u.Version {
		f.t.Errorf("Handle = %v, want a failure for version %s mentioning %q", res, u.Version, fragment)
	}
	f.wantNoExit()
	if left := f.leftovers(); len(left) != 0 {
		f.t.Errorf("temporary files left behind: %v", left)
	}
}

func TestHandleDownloadsVerifiesAndRestarts(t *testing.T) {
	f := newFixture(t, nil)
	if res := f.g.Handle(context.Background(), f.msg("0.2.0")); res != nil {
		t.Fatalf("Handle = %v, want nil (the restarted process reports the result)", res)
	}
	if f.replacedData != string(f.payload) || f.replacedVersion != "0.2.0" {
		t.Errorf("Replace got %q for version %q", f.replacedData, f.replacedVersion)
	}
	select {
	case code := <-f.exits:
		if code != 10 {
			t.Errorf("Exit(%d), want 10", code)
		}
	default:
		t.Error("Exit was not called")
	}
}

func TestHandleAcceptsHubRelativeURL(t *testing.T) {
	f := newFixture(t, nil)
	u := f.msg("0.2.0")
	u.Url = "/dl/ovp-agent_0.2.0_linux_amd64"
	if res := f.g.Handle(context.Background(), u); res != nil {
		t.Fatalf("Handle = %v, want success", res)
	}
	if f.replacedData != string(f.payload) {
		t.Error("the relative URL was not resolved against the hub address")
	}
}

// The hub announces <public_url>/dl/<name> when public_url is set, but the
// agent may reach the hub at another address (LAN, docker-compose). Only the
// file name is taken from the URL: the download always goes to the hub the
// agent is configured for.
func TestHandleDownloadsFromTheConfiguredHubOnly(t *testing.T) {
	for _, announced := range []string{
		"https://mon.example.com/dl/ovp-agent_0.2.0_linux_amd64",
		"https://mon.example.com:443/ovp/dl/ovp-agent_0.2.0_linux_amd64",
		"https://evil.example.com/dl/ovp-agent_0.2.0_linux_amd64?x=1#y",
	} {
		f := newFixture(t, nil)
		u := f.msg("0.2.0")
		u.Url = announced
		if res := f.g.Handle(context.Background(), u); res != nil {
			t.Fatalf("%s: Handle = %v, want success", announced, res)
		}
		if strings.Join(f.paths, " ") != "/dl/ovp-agent_0.2.0_linux_amd64" || f.replacedData != string(f.payload) {
			t.Errorf("%s: the hub got %v, want one request for /dl/ovp-agent_0.2.0_linux_amd64", announced, f.paths)
		}
	}
}

func TestHandleKeepsTheHubPathPrefix(t *testing.T) {
	var got []string
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path)
		w.Write([]byte("pretend this is the new ovp-agent binary"))
	}))
	t.Cleanup(hub.Close)
	f := newFixture(t, func(o *Options) { o.HubURL = hub.URL + "/ovp/" })
	for _, announced := range []string{"/dl/ovp-agent_0.2.0_linux_amd64", "https://mon.example.com/ovp/dl/ovp-agent_0.2.0_linux_amd64"} {
		got = nil
		u := f.msg("0.2.0")
		u.Url = announced
		if res := f.g.Handle(context.Background(), u); res != nil {
			t.Fatalf("%s: Handle = %v, want success", announced, res)
		}
		if strings.Join(got, " ") != "/ovp/dl/ovp-agent_0.2.0_linux_amd64" {
			t.Errorf("%s: the hub got %v, want /ovp/dl/ovp-agent_0.2.0_linux_amd64", announced, got)
		}
	}
}

func TestHandleRefusesManagedInstalls(t *testing.T) {
	for name, mod := range map[string]func(o *Options){
		"docker":           func(o *Options) { o.InstallType = "docker" },
		"package":          func(o *Options) { o.InstallType = "package" },
		"update_check off": func(o *Options) { o.UpdateCheck = false },
	} {
		f := newFixture(t, mod)
		res := f.g.Handle(context.Background(), f.msg("0.2.0"))
		if res == nil || res.Ok || res.Error != "managed install" || res.Version != "0.2.0" {
			t.Errorf("%s: Handle = %v, want error \"managed install\"", name, res)
		}
		if f.hits.Load() != 0 {
			t.Errorf("%s: nothing may be downloaded", name)
		}
		f.wantNoExit()
	}
}

func TestHandleSameVersionIsANoOp(t *testing.T) {
	f := newFixture(t, nil)
	res := f.g.Handle(context.Background(), f.msg("v0.1.0"))
	if res == nil || !res.Ok || res.Error != "" {
		t.Errorf("Handle = %v, want ok", res)
	}
	if f.hits.Load() != 0 {
		t.Error("nothing may be downloaded when already on the target version")
	}
	f.wantNoExit()
}

func TestHandleRejectsBadRequests(t *testing.T) {
	f := newFixture(t, nil)

	older := f.msg("0.0.9")
	f.wantFailure(older, "downgrade")

	invalid := f.msg("latest")
	f.wantFailure(invalid, "version")

	elsewhere := f.msg("0.2.0")
	elsewhere.Url = f.srv.URL + "/api/v1/devices"
	f.wantFailure(elsewhere, "/dl/")

	nested := f.msg("0.2.0")
	nested.Url = f.srv.URL + "/dl/x/ovp-agent_0.2.0_linux_amd64"
	f.wantFailure(nested, "/dl/")

	notAgent := f.msg("0.2.0")
	notAgent.Url = f.srv.URL + "/dl/install.sh"
	f.wantFailure(notAgent, "file name")

	otherArch := f.msg("0.2.0")
	otherArch.Url = f.srv.URL + "/dl/ovp-agent_0.2.0_linux_arm64"
	f.wantFailure(otherArch, "file name")

	otherOS := f.msg("0.2.0")
	otherOS.Url = f.srv.URL + "/dl/ovp-agent_0.2.0_windows_amd64.exe"
	f.wantFailure(otherOS, "file name")

	// Same version, other build metadata: not the file that was announced.
	f.wantFailure(func() *ovpv1.Upgrade {
		m := f.msg("0.2.0+a")
		m.Url = f.srv.URL + "/dl/ovp-agent_0.2.0+b_linux_amd64"
		return m
	}(), "file name")

	otherVersion := f.msg("0.2.0")
	otherVersion.Url = f.srv.URL + "/dl/ovp-agent_0.3.0_linux_amd64"
	f.wantFailure(otherVersion, "file name")

	for _, raw := range []string{"", "::", "/dl/", "/dl/%2e%2e"} {
		bad := f.msg("0.2.0")
		bad.Url = raw
		f.wantFailure(bad, "URL")
	}

	badSum := f.msg("0.2.0")
	badSum.Sha256 = "abc"
	f.wantFailure(badSum, "sha256")

	empty := f.msg("0.2.0")
	empty.Size = 0
	f.wantFailure(empty, "size")

	huge := f.msg("0.2.0")
	huge.Size = 65 << 20
	f.wantFailure(huge, "size")

	if f.hits.Load() != 0 {
		t.Errorf("%d requests were made for requests that must be rejected up front", f.hits.Load())
	}
}

func TestHandleVerifiesTheDownload(t *testing.T) {
	f := newFixture(t, nil)

	wrongSum := f.msg("0.2.0")
	wrongSum.Sha256 = strings.Repeat("00", 32)
	f.wantFailure(wrongSum, "sha256 mismatch")

	short := f.msg("0.2.0")
	short.Size = uint64(len(f.payload)) + 5
	f.wantFailure(short, "size mismatch")

	long := f.msg("0.2.0")
	long.Size = uint64(len(f.payload)) - 5
	f.wantFailure(long, "size mismatch")

	missing := f.msg("0.2.0")
	f.notFound = "/dl/ovp-agent_0.2.0_linux_amd64"
	f.wantFailure(missing, "404")

	if f.replacedVersion != "" {
		t.Error("Replace must not be called for a download that failed verification")
	}
}

func TestHandleReportsReplaceFailure(t *testing.T) {
	f := newFixture(t, nil)
	f.replaceErr = errors.New("the new binary does not run")
	f.wantFailure(f.msg("0.2.0"), "does not run")
}

func TestGuardWithoutPendingUpgrade(t *testing.T) {
	f := newFixture(t, nil)
	if f.g.Guard(context.Background(), make(chan struct{})) {
		t.Error("Guard must return false when no upgrade is pending")
	}
	if f.confirmed.Load() != 0 || f.rolledBack.Load() != 0 {
		t.Error("Guard must not touch anything when no upgrade is pending")
	}
}

func TestGuardConfirmsAfterWelcome(t *testing.T) {
	f := newFixture(t, nil)
	f.pending = true
	welcomed := make(chan struct{})
	close(welcomed)
	if !f.g.Guard(context.Background(), welcomed) {
		t.Fatal("Guard must return true once the hub has welcomed the new binary")
	}
	if f.confirmed.Load() != 1 || f.rolledBack.Load() != 0 {
		t.Errorf("confirmed=%d rolledBack=%d, want 1 and 0", f.confirmed.Load(), f.rolledBack.Load())
	}
	f.wantNoExit()
}

func TestGuardRollsBackAfterSixtySeconds(t *testing.T) {
	f := newFixture(t, nil)
	f.pending = true
	result := make(chan bool, 1)
	go func() { result <- f.g.Guard(context.Background(), make(chan struct{})) }()

	f.clk.BlockUntil(1) // Guard is waiting on its timer
	f.clk.Advance(59 * time.Second)
	select {
	case <-result:
		t.Fatal("Guard gave up before the 60s window ended")
	default:
	}
	f.clk.Advance(time.Second)

	select {
	case ok := <-result:
		if ok {
			t.Error("Guard must return false after a rollback")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Guard did not return")
	}
	if f.rolledBack.Load() != 1 || f.confirmed.Load() != 0 {
		t.Errorf("rolledBack=%d confirmed=%d, want 1 and 0", f.rolledBack.Load(), f.confirmed.Load())
	}
	if code := <-f.exits; code != 11 {
		t.Errorf("Exit(%d), want 11", code)
	}
}

func TestGuardLeavesBackupWhenStopped(t *testing.T) {
	f := newFixture(t, nil)
	f.pending = true
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if f.g.Guard(ctx, make(chan struct{})) {
		t.Error("Guard must return false when the process is stopping")
	}
	if f.confirmed.Load() != 0 || f.rolledBack.Load() != 0 {
		t.Error("a shutdown during the window must leave the backup for the next start")
	}
	f.wantNoExit()
}

func TestRollBackFailedStartWithoutPendingUpgrade(t *testing.T) {
	f := newFixture(t, nil)
	if f.g.rollBackFailedStart(context.Background()) {
		t.Error("rollBackFailedStart = true without a pending upgrade")
	}
	if f.rolledBack.Load() != 0 || f.confirmed.Load() != 0 {
		t.Error("a failed start without a pending upgrade must not touch the binary")
	}
	f.wantNoExit()
}

// A freshly upgraded binary that refuses the configuration rolls back at once
// instead of leaving the service manager to restart it for good (P3-r, R5).
func TestRollBackFailedStartRestoresThePreviousBinary(t *testing.T) {
	f := newFixture(t, nil)
	f.pending = true
	if !f.g.rollBackFailedStart(context.Background()) {
		t.Fatal("rollBackFailedStart = false with a pending upgrade")
	}
	if f.rolledBack.Load() != 1 || f.confirmed.Load() != 0 {
		t.Errorf("rolledBack=%d confirmed=%d, want 1 and 0", f.rolledBack.Load(), f.confirmed.Load())
	}
	f.wantNoExit() // the caller exits with ExitRolledBack
}

func TestRollBackFailedStartReportsAFailedRollback(t *testing.T) {
	f := newFixture(t, nil)
	f.pending = true
	f.g.rollback = func() error { f.rolledBack.Add(1); return errors.New("disk full") }
	if f.g.rollBackFailedStart(context.Background()) {
		t.Error("rollBackFailedStart = true although the rollback failed")
	}
	if f.rolledBack.Load() != 1 {
		t.Errorf("rolledBack=%d, want 1", f.rolledBack.Load())
	}
}

func TestNewRejectsBadHubURL(t *testing.T) {
	for _, hub := range []string{"", "mon.example.com", "ftp://mon.example.com"} {
		if _, err := New(Options{HubURL: hub}); err == nil {
			t.Errorf("New with hub %q should fail", hub)
		}
	}
}

func TestHandleRefusesRedirectAwayFromHub(t *testing.T) {
	var otherHits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHits.Add(1)
		w.Write([]byte("evil"))
	}))
	t.Cleanup(other.Close)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/dl/ovp-agent_0.2.0", http.StatusFound)
	}))
	t.Cleanup(hub.Close)

	f := newFixture(t, func(o *Options) { o.HubURL = hub.URL })
	u := f.msg("0.2.0")
	u.Url = hub.URL + "/dl/ovp-agent_0.2.0_linux_amd64"
	f.wantFailure(u, "redirected away from the hub")
	if otherHits.Load() != 0 {
		t.Error("the redirect target must not be contacted")
	}
	if f.replacedVersion != "" {
		t.Error("Replace must not be called")
	}
}

func TestHandleRejectsConcurrentUpgrade(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once atomic.Bool
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if once.CompareAndSwap(false, true) {
			close(started)
		}
		<-release
		w.Write([]byte("pretend this is the new ovp-agent binary"))
	}))
	t.Cleanup(hub.Close)

	f := newFixture(t, func(o *Options) { o.HubURL = hub.URL })
	u := f.msg("0.2.0")
	u.Url = hub.URL + "/dl/ovp-agent_0.2.0_linux_amd64"

	first := make(chan *ovpv1.UpgradeResult, 1)
	go func() { first <- f.g.Handle(context.Background(), u) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the first download never started")
	}

	res := f.g.Handle(context.Background(), u)
	if res == nil || res.Ok || !strings.Contains(res.Error, "another upgrade is in progress") {
		t.Errorf("second Handle = %v, want an in-progress refusal", res)
	}
	close(release)
	select {
	case res := <-first:
		if res != nil {
			t.Errorf("first Handle = %v, want nil", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first Handle did not finish")
	}
}

func TestHandleRefusesWhilePendingConfirmation(t *testing.T) {
	f := newFixture(t, nil)
	f.pending = true
	f.wantFailure(f.msg("0.2.0"), "awaiting confirmation")
	if f.hits.Load() != 0 {
		t.Error("nothing may be downloaded while an upgrade awaits confirmation")
	}
}

// Release file names say armv7 where GOARCH says arm, and end in .exe on Windows.
func TestHandleMatchesReleaseFileNamesOfThePlatform(t *testing.T) {
	g, err := New(Options{HubURL: "http://hub.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if g.goos != runtime.GOOS || g.goarch != ghrelease.ArchName(runtime.GOARCH) {
		t.Errorf("default platform %s/%s, want %s/%s", g.goos, g.goarch, runtime.GOOS, ghrelease.ArchName(runtime.GOARCH))
	}
	for _, c := range []struct{ goos, goarch, name string }{
		{"linux", ghrelease.ArchName("arm"), "ovp-agent_0.2.0_linux_armv7"},
		{"windows", "amd64", "ovp-agent_0.2.0_windows_amd64.exe"},
		{"freebsd", "amd64", "ovp-agent_0.2.0_freebsd_amd64"},
	} {
		g.goos, g.goarch = c.goos, c.goarch
		got, name, err := g.resolve("/dl/"+c.name, "0.2.0")
		if err != nil || !strings.HasSuffix(got, "/dl/"+c.name) || name != c.name {
			t.Errorf("%s: got %q, %q, %v", c.name, got, name, err)
		}
	}
	g.goos, g.goarch = "linux", "armv7"
	if _, _, err := g.resolve("/dl/ovp-agent_0.2.0_linux_amd64", "0.2.0"); err == nil {
		t.Error("an amd64 file was accepted on armv7")
	}
	g.goos, g.goarch = "freebsd", "amd64"
	if _, _, err := g.resolve("/dl/ovp-agent_0.2.0_linux_amd64", "0.2.0"); err == nil {
		t.Error("a linux file was accepted on freebsd")
	}
}

func TestHandleRequiresSignatureWithReleaseKey(t *testing.T) {
	f := newFixture(t, nil)
	f.useReleaseKey()
	u := f.msg("0.2.0")
	u.Sums, u.SumsSig = nil, nil // an older hub, or one without the signed list
	f.wantFailure(u, "no signed checksum list")
	if f.hits.Load() != 0 {
		t.Errorf("%d downloads before the signature check", f.hits.Load())
	}
	if f.replacedVersion != "" {
		t.Error("the binary was replaced")
	}
}

func TestHandleVerifiesSignedDigest(t *testing.T) {
	f := newFixture(t, nil)
	f.useReleaseKey()
	if res := f.g.Handle(context.Background(), f.msg("0.2.0")); res != nil {
		t.Fatalf("Handle = %v, want nil (replaced)", res)
	}
	if f.replacedData != string(f.payload) || f.replacedVersion != "0.2.0" {
		t.Errorf("replaced with %q, %q", f.replacedData, f.replacedVersion)
	}
}

// The hub sends a signed list and a sha256 that agree with each other but not
// with what it serves: the download is checked against the signed digest.
func TestHandleSignedDigestMismatch(t *testing.T) {
	f := newFixture(t, nil)
	f.useReleaseKey()
	u := f.msg("0.2.0")
	u.Sha256 = hexSum([]byte("the released agent"))
	u.Sums = []byte(u.Sha256 + "  ovp-agent_0.2.0_linux_amd64\n")
	u.SumsSig = sign(t, f.seed, u.Sums)
	f.wantFailure(u, "sha256 mismatch")
	if f.replacedVersion != "" {
		t.Error("the binary was replaced")
	}
	if l := f.leftovers(); len(l) != 0 {
		t.Errorf("leftovers: %v", l)
	}
}

// A signed list of an older release (replayed by a dishonest hub) does not
// name the requested version's file.
func TestHandleRejectsReplayedOlderList(t *testing.T) {
	f := newFixture(t, nil)
	f.useReleaseKey()
	old := f.msg("0.1.5")
	u := f.msg("0.2.0")
	u.Sums, u.SumsSig = old.Sums, old.SumsSig
	f.wantFailure(u, "does not list ovp-agent_0.2.0_linux_amd64")
	if f.hits.Load() != 0 {
		t.Errorf("%d downloads", f.hits.Load())
	}
}

// A valid signature does not make an older version acceptable.
func TestHandleSignedDowngradeIsRefused(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.CurrentVersion = "0.3.0" })
	f.useReleaseKey()
	f.wantFailure(f.msg("0.2.0"), "refusing to downgrade")
	if f.hits.Load() != 0 {
		t.Errorf("%d downloads", f.hits.Load())
	}
}

func TestHandleWithoutKeyKeepsShaOnly(t *testing.T) {
	var logs strings.Builder
	f := newFixture(t, func(o *Options) { o.Log = slog.New(slog.NewTextHandler(&logs, nil)) })
	u := f.msg("0.2.0") // no signed list: the placeholder key is in place
	if res := f.g.Handle(context.Background(), u); res != nil {
		t.Fatalf("Handle = %v, want nil (replaced)", res)
	}
	if f.replacedVersion != "0.2.0" {
		t.Fatal("not replaced")
	}
	f.pending = false
	f.g.o.CurrentVersion = "0.2.0"
	if res := f.g.Handle(context.Background(), f.msg("0.3.0")); res != nil {
		t.Fatalf("second Handle = %v", res)
	}
	if n := strings.Count(logs.String(), "development build without a release key"); n != 1 {
		t.Errorf("%d warnings about the missing release key, want 1:\n%s", n, logs.String())
	}
}
