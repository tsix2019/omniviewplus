package prober

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/probe"
)

type pushEnv struct {
	*hubtest.Env
	T     *testing.T
	p     *Prober
	id    int64
	token string
}

// newPushEnv has one push probe: interval 300 s, grace 60 s.
func newPushEnv(t *testing.T) *pushEnv {
	t.Helper()
	e := hubtest.New(t)
	p := New(Options{Store: e.Store, Clock: e.Clock})
	p.RegisterRoutes(e.Server)
	token, hash := ingest.NewToken("ovp_hb_")
	id, err := e.Store.AddProbe(context.Background(), &store.Probe{Name: "nightly backup", Kind: "push",
		IntervalSec: 300, TimeoutSec: 10, Severity: "critical", Enabled: true,
		Params: store.ProbeParams{GraceSec: 60}}, hash)
	if err != nil {
		t.Fatal(err)
	}
	return &pushEnv{Env: e, T: t, p: p, id: id, token: token}
}

const anonymous = hubtest.Anonymous

func (e *pushEnv) beat(method, query string) int {
	e.T.Helper()
	return e.Do(anonymous, method, "/api/v1/push/"+e.token+query, nil).Status
}

func (e *pushEnv) state() (ok *bool, detail string, results int) {
	e.T.Helper()
	p, err := e.Store.ProbeByID(context.Background(), e.id)
	if err != nil {
		e.T.Fatal(err)
	}
	db := e.Store.Reader()
	if err := db.QueryRow(`SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ?`, e.id).Scan(&results); err != nil {
		e.T.Fatal(err)
	}
	if results > 0 {
		if err := db.QueryRow(`SELECT detail FROM probe_results_raw WHERE probe_id = ? ORDER BY ts DESC LIMIT 1`, e.id).Scan(&detail); err != nil {
			e.T.Fatal(err)
		}
	}
	return p.LastOK, detail, results
}

func (e *pushEnv) wantState(when string, wantOK bool, wantDetail string, wantResults int) {
	e.T.Helper()
	ok, detail, results := e.state()
	if ok == nil || *ok != wantOK || detail != wantDetail || results != wantResults {
		e.T.Fatalf("%s: ok=%v detail=%q results=%d; want ok=%v detail=%q results=%d",
			when, ok, detail, results, wantOK, wantDetail, wantResults)
	}
}

func TestHeartbeatKeepsProbeUp(t *testing.T) {
	e := newPushEnv(t)
	ctx := context.Background()

	rec := e.Do(anonymous, "GET", "/api/v1/push/"+e.token, nil)
	if rec.Status != 200 {
		t.Fatalf("status %d, want 200; body: %s", rec.Status, rec.Body)
	}
	var body map[string]bool
	rec.JSON(&body)
	if !body["ok"] {
		t.Fatalf("body = %v", body)
	}
	e.wantState("after a heartbeat", true, "heartbeat received", 1)

	// Still inside interval + grace: nothing is written.
	e.Clock.Advance(6 * time.Minute)
	e.p.Tick(ctx)
	e.wantState("at exactly interval + grace", true, "heartbeat received", 1)

	e.Clock.Advance(time.Second)
	e.p.Tick(ctx)
	e.wantState("one second late", false, "no heartbeat for 6m1s", 2)

	// A POST works the same way and brings the probe back.
	e.Clock.Advance(time.Second)
	if code := e.beat("POST", ""); code != 200 {
		t.Fatalf("POST status = %d", code)
	}
	e.wantState("after the next heartbeat", true, "heartbeat received", 3)
}

func TestMissedHeartbeatRepeatsFailures(t *testing.T) {
	e := newPushEnv(t)
	ctx := context.Background()
	e.beat("GET", "")

	e.Clock.Advance(6*time.Minute + time.Second)
	e.p.Tick(ctx)
	e.wantState("first failure", false, "no heartbeat for 6m1s", 2)

	// Failing results repeat every min(interval, 60 s), so that "N failures
	// in a row" probe rules fire.
	e.Clock.Advance(59 * time.Second)
	e.p.Tick(ctx)
	e.wantState("59 s later", false, "no heartbeat for 6m1s", 2)
	e.Clock.Advance(time.Second)
	e.p.Tick(ctx)
	e.wantState("60 s later", false, "no heartbeat for 7m1s", 3)
	e.Clock.Advance(60 * time.Second)
	e.p.Tick(ctx)
	e.wantState("120 s later", false, "no heartbeat for 8m1s", 4)
}

func TestNeverBeatenProbeGetsAFullWindow(t *testing.T) {
	e := newPushEnv(t)
	ctx := context.Background()

	e.p.Tick(ctx) // first sight: the waiting period starts here
	if ok, _, results := e.state(); ok != nil || results != 0 {
		t.Fatalf("a new push probe must have no result yet: ok=%v results=%d", ok, results)
	}
	e.Clock.Advance(6 * time.Minute)
	e.p.Tick(ctx)
	if _, _, results := e.state(); results != 0 {
		t.Fatal("no failure inside the first interval + grace")
	}
	e.Clock.Advance(time.Second)
	e.p.Tick(ctx)
	e.wantState("after the first window", false, "no heartbeat for 6m1s", 1)
}

func TestReportedDown(t *testing.T) {
	e := newPushEnv(t)
	ctx := context.Background()

	if code := e.beat("GET", "?status=down&msg=disk+full%0Aon+%2Fdata"); code != 200 {
		t.Fatalf("status = %d", code)
	}
	e.wantState("reported down", false, "reported down: disk fullon /data", 1)

	// It stays down even though a request arrived recently.
	e.Clock.Advance(60 * time.Second)
	e.p.Tick(ctx)
	e.wantState("one minute later", false, "reported down: disk fullon /data", 2)

	e.Clock.Advance(time.Second)
	if code := e.beat("GET", "?status=up"); code != 200 {
		t.Fatalf("status = %d", code)
	}
	e.wantState("after status=up", true, "heartbeat received", 3)

	e.Clock.Advance(time.Second)
	if code := e.beat("GET", "?status=down"); code != 200 {
		t.Fatalf("status = %d", code)
	}
	e.wantState("down without a message", false, "reported down", 4)

	long := strings.Repeat("x", 300)
	e.Clock.Advance(time.Second)
	e.beat("GET", "?status=down&msg="+long)
	if _, detail, _ := e.state(); detail != "reported down: "+strings.Repeat("x", 200) {
		t.Errorf("long message not cut to 200 characters: %d characters", len(detail))
	}
}

func TestHeartbeatRejections(t *testing.T) {
	e := newPushEnv(t)
	other, _ := ingest.NewToken("ovp_hb_")
	device, _ := ingest.NewToken("ovp_dev_")

	for name, path := range map[string]string{
		"unknown token":  "/api/v1/push/" + other,
		"wrong prefix":   "/api/v1/push/" + device,
		"garbage":        "/api/v1/push/x",
		"token and more": "/api/v1/push/" + e.token + "x",
	} {
		if rec := e.Do(anonymous, "GET", path, nil); rec.Status != 404 {
			t.Errorf("%s: status %d, want 404", name, rec.Status)
		}
	}
	if code := e.beat("GET", "?status=maybe"); code != 400 {
		t.Errorf("bad status value: status %d, want 400", code)
	}
	if _, _, results := e.state(); results != 0 {
		t.Fatalf("rejected requests wrote %d results", results)
	}

	// A disabled probe answers like an unknown token.
	p, _ := e.Store.ProbeByID(context.Background(), e.id)
	p.Enabled = false
	if err := e.Store.ReplaceProbe(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if code := e.beat("GET", ""); code != 404 {
		t.Errorf("disabled probe: status %d, want 404", code)
	}
}

func TestHeartbeatRateLimit(t *testing.T) {
	e := newPushEnv(t)
	for i := 0; i < 60; i++ {
		if code := e.beat("GET", ""); code != 200 {
			t.Fatalf("request %d: status %d, want 200", i+1, code)
		}
	}
	rec := e.Do(anonymous, "GET", "/api/v1/push/"+e.token, nil)
	if rec.Status != http.StatusTooManyRequests || rec.Header.Get("Retry-After") != "60" {
		t.Fatalf("request 61: status %d, Retry-After %q; want 429 and 60", rec.Status, rec.Header.Get("Retry-After"))
	}
	if rec.ErrorCode() != "rate_limited" {
		t.Errorf("body = %s, want code rate_limited", rec.Body)
	}

	e.Clock.Advance(59 * time.Second)
	if code := e.beat("GET", ""); code != 429 {
		t.Errorf("59 s into the window: status %d, want 429", code)
	}
	e.Clock.Advance(time.Second)
	if code := e.beat("GET", ""); code != 200 {
		t.Errorf("a minute later: status %d, want 200", code)
	}
}

func TestPushStateSurvivesRestart(t *testing.T) {
	e := newPushEnv(t)
	ctx := context.Background()
	e.beat("GET", "")

	// Restart while up: the last heartbeat time is restored from the database.
	e.Clock.Advance(5 * time.Minute)
	restarted := New(e.p.o)
	restarted.Tick(ctx)
	e.wantState("restart inside the window", true, "heartbeat received", 1)
	e.Clock.Advance(time.Minute + time.Second)
	restarted.Tick(ctx)
	e.wantState("window measured from the last heartbeat", false, "no heartbeat for 6m1s", 2)

	// Restart while failing: it keeps failing, with no fresh waiting period.
	e.Clock.Advance(5 * time.Minute)
	again := New(e.p.o)
	again.Tick(ctx)
	if ok, detail, results := e.state(); ok == nil || *ok || results != 3 || !strings.HasPrefix(detail, "no heartbeat for ") {
		t.Fatalf("restart while failing: ok=%v detail=%q results=%d", ok, detail, results)
	}
}

func TestTokenIsNotStored(t *testing.T) {
	e := newPushEnv(t)
	e.beat("GET", "?status=down&msg=x")
	var n int
	err := e.Store.Reader().QueryRow(`SELECT
		(SELECT COUNT(*) FROM probes WHERE push_token_hash = ?1 OR target = ?1 OR instr(params, ?1) > 0)
		+ (SELECT COUNT(*) FROM probe_results_raw WHERE instr(detail, ?1) > 0)`, e.token).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("the plain heartbeat token was written to the database")
	}
}

// An unknown token and the token of a disabled probe get byte-identical
// answers, so the endpoint does not tell whether a token exists.
func TestUnknownAndDisabledLookAlike(t *testing.T) {
	e := newPushEnv(t)
	other, _ := ingest.NewToken("ovp_hb_")
	unknown := e.Do(anonymous, "GET", "/api/v1/push/"+other, nil)

	p, _ := e.Store.ProbeByID(context.Background(), e.id)
	p.Enabled = false
	if err := e.Store.ReplaceProbe(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	disabled := e.Do(anonymous, "GET", "/api/v1/push/"+e.token, nil)
	if unknown.Status != 404 || disabled.Status != unknown.Status || string(disabled.Body) != string(unknown.Body) {
		t.Fatalf("unknown: %d %s\ndisabled: %d %s", unknown.Status, unknown.Body, disabled.Status, disabled.Body)
	}
}

func TestReportedDownMessageIsCleaned(t *testing.T) {
	e := newPushEnv(t)
	// U+202E (right-to-left override) and a tab are dropped (decision D2).
	if code := e.beat("GET", "?status=down&msg=%E2%80%AEdisk%09full"); code != 200 {
		t.Fatalf("status = %d", code)
	}
	e.wantState("reported down", false, "reported down: diskfull", 1)
}

// After a restart a push probe is judged in the first round, not one
// interval after its last result.
func TestPushJudgedAtOnceAfterRestart(t *testing.T) {
	e := newPushEnv(t)
	ctx := context.Background()
	e.beat("GET", "?status=down")
	e.wantState("reported down", false, "reported down", 1)

	e.Clock.Advance(61 * time.Second)
	restarted := New(e.p.o)
	restarted.Tick(ctx)
	if ok, detail, results := e.state(); ok == nil || *ok || results != 2 || !strings.HasPrefix(detail, "no heartbeat for ") {
		t.Fatalf("first round after a restart: ok=%v detail=%q results=%d", ok, detail, results)
	}
}

// Neither the access path nor the heartbeat handler logs the token or its
// hash when something fails.
func TestHeartbeatErrorsDoNotLogTheToken(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	prev := slog.Default()
	slog.SetDefault(log)
	t.Cleanup(func() { slog.SetDefault(prev) })

	e := newPushEnv(t)
	e.p.log = log
	e.Store.Close() // every lookup fails from now on
	if code := e.beat("GET", "?status=down&msg=x"); code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", code)
	}
	out := buf.String()
	if out == "" {
		t.Fatal("the failure was not logged")
	}
	if strings.Contains(out, e.token) || strings.Contains(out, ingest.HashToken(e.token)) {
		t.Fatalf("the log holds the token or its hash:\n%s", out)
	}
}

// ServeMux sends HEAD to the GET pattern; a HEAD is refused before the
// token is looked up and records nothing.
func TestHeadIsNotAHeartbeat(t *testing.T) {
	e := newPushEnv(t)
	rec := e.DoRaw(anonymous, "HEAD", "/api/v1/push/"+e.token, nil)
	if rec.Status != http.StatusMethodNotAllowed || rec.Header.Get("Allow") != "GET, POST" {
		t.Fatalf("HEAD: status %d, Allow %q; want 405 and GET, POST", rec.Status, rec.Header.Get("Allow"))
	}
	if _, _, results := e.state(); results != 0 {
		t.Fatalf("HEAD wrote %d results", results)
	}
}

// A heartbeat whose result the store does not take in time answers 500 and
// leaves the probe's state as it was.
func TestDroppedHeartbeatIsAnError(t *testing.T) {
	old := writeTimeout
	writeTimeout = 50 * time.Millisecond
	t.Cleanup(func() { writeTimeout = old })

	e := newPushEnv(t)
	e.p.log = slog.New(slog.DiscardHandler) // the dropped result is logged
	ctx := context.Background()
	e.p.Tick(ctx) // first sight: waiting for the first heartbeat starts now

	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	blocked := make(chan error, 1)
	go func() {
		blocked <- e.Store.Write(ctx, func(*sql.Tx) error {
			once.Do(func() { close(started) })
			<-release
			return nil
		})
	}()
	wait(t, "the writer to block", started)
	e.Clock.Advance(5 * time.Minute)
	code := e.beat("GET", "")
	close(release)
	if err := <-blocked; err != nil {
		t.Fatal(err)
	}
	if code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", code)
	}

	// The dropped heartbeat did not count: the first window still ends 6 min
	// after first sight.
	e.Clock.Advance(time.Minute + time.Second)
	e.p.Tick(ctx)
	e.wantState("after the first window", false, "no heartbeat for 6m1s", 1)

	// A cancelled request is not stored either.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	p, err := e.Store.ProbeByID(ctx, e.id)
	if err != nil {
		t.Fatal(err)
	}
	if e.p.record(cctx, p.ID, probe.Result{OK: true}, e.Clock.Now()) {
		t.Fatal("record with a cancelled context reported success")
	}
}

func pushStateOf(p *Prober, id int64) *pushState {
	p.mu.Lock()
	defer p.mu.Unlock()
	st, _ := p.state[id].(*pushState)
	return st
}

// Disabling or deleting a push probe frees its state, rate limiter included.
func TestPushStateIsFreed(t *testing.T) {
	e := newPushEnv(t)
	ctx := context.Background()
	for range 60 {
		e.beat("GET", "")
	}
	if code := e.beat("GET", ""); code != http.StatusTooManyRequests {
		t.Fatalf("request 61: status %d, want 429", code)
	}

	p, _ := e.Store.ProbeByID(ctx, e.id)
	p.Enabled = false
	if err := e.Store.ReplaceProbe(ctx, p); err != nil {
		t.Fatal(err)
	}
	e.p.Tick(ctx)
	if pushStateOf(e.p, e.id) != nil {
		t.Fatal("a disabled probe keeps its state")
	}
	p.Enabled = true
	if err := e.Store.ReplaceProbe(ctx, p); err != nil {
		t.Fatal(err)
	}
	if code := e.beat("GET", ""); code != 200 {
		t.Fatalf("re-enabled within the same minute: status %d, want 200 (a fresh limiter)", code)
	}

	if err := e.Store.DeleteProbe(ctx, e.id); err != nil {
		t.Fatal(err)
	}
	if pushStateOf(e.p, e.id) == nil {
		t.Fatal("test setup: the heartbeat created no state")
	}
	e.p.Tick(ctx)
	if pushStateOf(e.p, e.id) != nil {
		t.Fatal("a deleted probe keeps its state")
	}
	if code := e.beat("GET", ""); code != 404 {
		t.Fatalf("deleted probe: status %d, want 404", code)
	}
}

// Beat and Tick share the state map; run them together under -race.
func TestBeatAndTickConcurrently(t *testing.T) {
	e := newPushEnv(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 10 {
				down := (i+j)%3 == 0
				if err := e.p.Beat(ctx, e.token, down, "m"); err != nil && !errors.Is(err, ErrRateLimited) {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 20 {
			e.p.Tick(ctx)
		}
	}()
	wg.Wait()
	// Results with the same timestamp share one row, so only check that
	// the probe has a result and its state is still there.
	if ok, _, results := e.state(); ok == nil || results == 0 || pushStateOf(e.p, e.id) == nil {
		t.Fatalf("after the run: ok=%v results=%d", ok, results)
	}
}
