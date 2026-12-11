package update

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

type memSettings struct {
	mu sync.Mutex
	m  map[string]string
}

func newMemSettings() *memSettings { return &memSettings{m: map[string]string{}} }

func (s *memSettings) GetSetting(_ context.Context, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	return v, ok, nil
}

func (s *memSettings) SetSetting(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = value
	return nil
}

// signalClock reports every timer or ticker the code under test arms, so a
// test can advance the fake clock only once the goroutine is really waiting.
type signalClock struct {
	clock.Clock
	armed chan struct{}
}

func (c signalClock) After(d time.Duration) <-chan time.Time {
	ch := c.Clock.After(d)
	c.armed <- struct{}{}
	return ch
}

func (c signalClock) NewTicker(d time.Duration) clock.Ticker {
	t := c.Clock.NewTicker(d)
	c.armed <- struct{}{}
	return t
}

// await fails the test instead of hanging if the signal never arrives.
func await(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

var t0 = time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)

func newService(t *testing.T, version string, enabled bool) (*Service, *ghtest.Server, *memSettings, *clock.Fake) {
	t.Helper()
	gh := ghtest.New(t, testRepo)
	fake := clock.NewFake(t0)
	settings := newMemSettings()
	repo, err := OpenRepo(filepath.Join(t.TempDir(), "agents"))
	if err != nil {
		t.Fatal(err)
	}
	s := New(Options{
		Settings: settings,
		Clock:    fake,
		GitHub:   &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()},
		Repo:     repo,
		Enabled:  enabled,
		Version:  version,
	})
	return s, gh, settings, fake
}

func TestCheckNowStoresResult(t *testing.T) {
	s, gh, settings, _ := newService(t, "0.1.0", true)
	gh.Publish("0.2.0", nil)

	st, err := s.CheckNow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Status{
		Enabled: true, CheckedAt: t0.UnixMilli(), Latest: "0.2.0", Available: true,
		NotesURL: "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0",
	}
	if st != want {
		t.Errorf("status = %+v\nwant     %+v", st, want)
	}
	for key, wantVal := range map[string]string{
		KeyLatest:    "0.2.0",
		KeyCheckedAt: "1800014400000",
		KeyNotesURL:  "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0",
	} {
		if got := settings.m[key]; got != wantVal {
			t.Errorf("settings[%s] = %q, want %q", key, got, wantVal)
		}
	}
	if again, err := s.Status(context.Background()); err != nil || again != want {
		t.Errorf("Status() = %+v, %v", again, err)
	}
}

func TestStatusBeforeAnyCheck(t *testing.T) {
	s, _, _, _ := newService(t, "0.1.0", true)
	st, err := s.Status(context.Background())
	if err != nil || st != (Status{Enabled: true}) {
		t.Fatalf("Status = %+v, %v", st, err)
	}
}

func TestAvailableOnlyForNewerReleases(t *testing.T) {
	for current, want := range map[string]bool{"0.1.0": true, "0.2.0": false, "0.3.0": false, "dev": false} {
		s, gh, _, _ := newService(t, current, true)
		gh.Publish("0.2.0", nil)
		st, err := s.CheckNow(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if st.Available != want {
			t.Errorf("current %s: Available = %v, want %v", current, st.Available, want)
		}
	}
}

func TestFailedCheckKeepsPreviousResult(t *testing.T) {
	s, gh, settings, fake := newService(t, "0.1.0", true)
	gh.Publish("0.2.0", nil)
	if _, err := s.CheckNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	fake.Advance(time.Hour)
	gh.SetAPIStatus(http.StatusInternalServerError)
	if _, err := s.CheckNow(context.Background()); err == nil {
		t.Fatal("expected an error when GitHub is unreachable")
	}
	if settings.m[KeyLatest] != "0.2.0" || settings.m[KeyCheckedAt] != "1800014400000" ||
		settings.m[KeyNotesURL] != "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0" {
		t.Errorf("a failed check must not change stored results: %v", settings.m)
	}
}

// Privacy: with update checks off, nothing is ever sent.
func TestDisabledNeverContactsGitHub(t *testing.T) {
	s, gh, _, _ := newService(t, "0.1.0", false)
	gh.Publish("0.2.0", nil)

	done := make(chan struct{})
	go func() { s.Run(context.Background()); close(done) }()
	await(t, done, "Run to return immediately when disabled")

	if _, err := s.CheckNow(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Errorf("CheckNow = %v, want ErrDisabled", err)
	}
	if st, _ := s.Status(context.Background()); st.Enabled {
		t.Error("Status.Enabled must be false")
	}
	if n := len(gh.Requests()); n != 0 {
		t.Errorf("%d requests were sent although checks are disabled", n)
	}
}

func TestRunChecksAfterFiveMinutesThenDaily(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	gh.Publish("0.2.0", nil)
	fake := clock.NewFake(t0)
	clk := signalClock{Clock: fake, armed: make(chan struct{}, 4)}
	checked := make(chan struct{}, 4)
	settings := newMemSettings()
	repo, _ := OpenRepo(filepath.Join(t.TempDir(), "agents"))
	s := New(Options{
		Settings: settings, Clock: clk, Repo: repo, Enabled: true, Version: "0.1.0",
		GitHub: &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()},
	})
	s.afterCheck = func() { checked <- struct{}{} }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()

	await(t, clk.armed, "the first-check timer")
	fake.Advance(FirstCheckDelay - time.Second)
	if n := len(gh.Requests()); n != 0 {
		t.Fatalf("checked %d times before the 5 minute delay elapsed", n)
	}
	fake.Advance(time.Second)
	await(t, checked, "the first check")
	if settings.m[KeyLatest] != "0.2.0" {
		t.Fatalf("first check did not store the result: %v", settings.m)
	}

	await(t, clk.armed, "the daily ticker")
	gh.Publish("0.3.0", nil)
	fake.Advance(CheckInterval)
	await(t, checked, "the second check")
	if settings.m[KeyLatest] != "0.3.0" {
		t.Fatalf("daily check did not store the result: %v", settings.m)
	}

	cancel()
	await(t, done, "Run to stop after cancel")
}

func TestSafeNotesURL(t *testing.T) {
	const ok = "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0"
	for raw, want := range map[string]string{
		ok:                                  ok,
		"javascript:alert(1)":               "",
		"http://github.com/x":               "",
		"https://evil.example/x":            "",
		"https://github.com.evil.example/x": "",
		"https://user@github.com/x":         "",
		"https://github.com:8443/x":         "",
		"data:text/html,x":                  "",
		"//github.com/x":                    "",
		"":                                  "",
		"%zz":                               "",
		"https://github.com:/x":             "",
	} {
		if got := safeNotesURL(raw); got != want {
			t.Errorf("safeNotesURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

type staticRT struct{ body string }

func (r staticRT) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: 200, Status: "200 OK", Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header:  http.Header{"Content-Type": {"application/json"}},
		Body:    io.NopCloser(strings.NewReader(r.body)),
		Request: req,
	}, nil
}

// A spoofed API answer must not put a javascript: link into the settings.
func TestCheckNowDropsUnsafeNotesURL(t *testing.T) {
	s, _, settings, _ := newService(t, "0.1.0", true)
	s.gh = &ghrelease.Client{Repo: testRepo, HTTP: &http.Client{
		Transport: staticRT{`{"tag_name":"v0.2.0","html_url":"javascript:alert(1)","assets":[]}`},
	}}
	st, err := s.CheckNow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Latest != "0.2.0" || st.NotesURL != "" || settings.m[KeyNotesURL] != "" {
		t.Errorf("status = %+v, settings = %v", st, settings.m)
	}
}

func TestCheckNowCooldownAndSharing(t *testing.T) {
	s, gh, _, fake := newService(t, "0.1.0", true)
	gh.Publish("0.2.0", nil)
	ctx := context.Background()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.CheckNow(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := len(gh.Requests()); n != 1 {
		t.Fatalf("concurrent CheckNow sent %d requests, want 1", n)
	}

	gh.Publish("0.3.0", nil)
	fake.Advance(ManualCheckCooldown - time.Second)
	st, err := s.CheckNow(ctx)
	if err != nil || st.Latest != "0.2.0" || len(gh.Requests()) != 1 {
		t.Fatalf("inside the cooldown: %+v, %v, %d requests", st, err, len(gh.Requests()))
	}
	fake.Advance(time.Second)
	st, err = s.CheckNow(ctx)
	if err != nil || st.Latest != "0.3.0" || len(gh.Requests()) != 2 {
		t.Fatalf("after the cooldown: %+v, %v, %d requests", st, err, len(gh.Requests()))
	}
}

func TestCheckNowCooldownAlsoCoversFailures(t *testing.T) {
	s, gh, _, fake := newService(t, "0.1.0", true)
	gh.SetAPIStatus(http.StatusInternalServerError)
	ctx := context.Background()
	if _, err := s.CheckNow(ctx); err == nil {
		t.Fatal("expected an error")
	}
	n := len(gh.Requests())
	if _, err := s.CheckNow(ctx); err == nil {
		t.Fatal("expected the previous error inside the cooldown")
	}
	if len(gh.Requests()) != n {
		t.Error("a repeated call inside the cooldown reached GitHub")
	}
	fake.Advance(ManualCheckCooldown)
	gh.SetAPIStatus(0)
	gh.Publish("0.2.0", nil)
	if _, err := s.CheckNow(ctx); err != nil {
		t.Fatalf("after the cooldown: %v", err)
	}
}

func TestCancelledCheckIsNotCached(t *testing.T) {
	s, gh, _, _ := newService(t, "0.1.0", true)
	gh.Publish("0.2.0", nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.CheckNow(ctx); err == nil {
		t.Fatal("expected an error from a cancelled context")
	}
	// Same clock instant: a cached failure would still be inside the cooldown.
	st, err := s.CheckNow(context.Background())
	if err != nil || st.Latest != "0.2.0" {
		t.Fatalf("CheckNow after a cancelled call = %+v, %v", st, err)
	}
}

func TestAvailableRequiresValidLatest(t *testing.T) {
	s, _, settings, _ := newService(t, "0.1.0", true)
	settings.m[KeyLatest] = "not-a-version"
	if st, _ := s.Status(context.Background()); st.Available {
		t.Error("Available with an invalid stored latest version")
	}
}

func TestLogTextBoundsAndFlattens(t *testing.T) {
	got := logText("a\nb\r" + strings.Repeat("x", 500))
	if strings.ContainsAny(got, "\r\n") || len(got) > 203 {
		t.Errorf("logText = %q (%d bytes)", got, len(got))
	}
}
