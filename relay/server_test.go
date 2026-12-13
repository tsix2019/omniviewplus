package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

type fakeSender struct {
	mu     sync.Mutex
	got    []Message
	errFor map[string]error // by token
}

func (f *fakeSender) Send(_ context.Context, m *Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, *m)
	return f.errFor[m.Token]
}

func (f *fakeSender) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.got)
}

type serverFixture struct {
	srv       *Server
	h         http.Handler
	clk       *clock.Fake
	log       *bytes.Buffer
	apns, fcm *fakeSender
}

func newServerFixture(tweak func(*Options)) *serverFixture {
	f := &serverFixture{
		clk:  clock.NewFake(time.Unix(1_790_000_000, 0)),
		log:  &bytes.Buffer{},
		apns: &fakeSender{errFor: map[string]error{}},
		fcm:  &fakeSender{errFor: map[string]error{}},
	}
	o := Options{
		Senders: map[string]Sender{ProviderAPNs: f.apns, ProviderFCM: f.fcm},
		Clock:   f.clk,
		Log:     slog.New(slog.NewJSONHandler(f.log, nil)),
	}
	if tweak != nil {
		tweak(&o)
	}
	f.srv = NewServer(o)
	f.h = f.srv.Handler()
	return f
}

func (f *serverFixture) push(t *testing.T, remote string, xff string, body any) (*httptest.ResponseRecorder, Response) {
	t.Helper()
	var raw []byte
	if s, ok := body.(string); ok {
		raw = []byte(s)
	} else {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest("POST", "/v1/push", bytes.NewReader(raw))
	req.RemoteAddr = remote
	req.Header.Set("Content-Type", "application/json")
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	var resp Response
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v: %s", err, rec.Body)
		}
	}
	return rec, resp
}

func fcmMsg(token string) Message {
	return Message{Provider: ProviderFCM, Token: token, Title: "t", Body: "b", Severity: "warning",
		Data: map[string]string{"alert_id": "1", "hub": "h", "event": "fired"}}
}

func req(msgs ...Message) Request { return Request{Messages: msgs} }

func results(r Response) string {
	var out []string
	for _, x := range r.Results {
		if x.OK {
			out = append(out, "ok")
		} else {
			out = append(out, x.Error)
		}
	}
	return strings.Join(out, ",")
}

const peer = "192.0.2.10:5555"

func TestPushDispatchesByProvider(t *testing.T) {
	f := newServerFixture(nil)
	apns := Message{Provider: ProviderAPNs, Token: hexToken, Title: "t", Body: "b"}
	rec, resp := f.push(t, peer, "", req(apns, fcmMsg("f1")))
	if rec.Code != 200 || results(resp) != "ok,ok" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if f.apns.count() != 1 || f.fcm.count() != 1 || f.apns.got[0].Env != "production" {
		t.Fatalf("apns got %+v, fcm got %+v", f.apns.got, f.fcm.got)
	}
}

func TestResultsMapSenderErrors(t *testing.T) {
	f := newServerFixture(nil)
	f.fcm.errFor["inv"] = NewProviderError(404, "UNREGISTERED", ErrInvalidToken)
	f.fcm.errFor["slow"] = NewProviderError(429, "QUOTA_EXCEEDED", ErrThrottled)
	f.fcm.errFor["boom"] = errors.New("dial tcp 10.0.0.1:443: i/o timeout")
	_, resp := f.push(t, peer, "", req(fcmMsg("inv"), fcmMsg("slow"), fcmMsg("boom"), fcmMsg("a b")))
	if got := results(resp); got != "invalid_token,rate_limited,provider_error,invalid_token" {
		t.Fatalf("results = %s", got)
	}
	if f.fcm.count() != 3 {
		t.Fatalf("the malformed token reached the sender: %d sends", f.fcm.count())
	}
}

func TestUnconfiguredProvider(t *testing.T) {
	f := newServerFixture(func(o *Options) { delete(o.Senders, ProviderAPNs) })
	apns := Message{Provider: ProviderAPNs, Token: hexToken, Title: "t", Body: "b"}
	_, resp := f.push(t, peer, "", req(apns, fcmMsg("f1")))
	if got := results(resp); got != "provider_error,ok" {
		t.Fatalf("results = %s", got)
	}
	if !strings.Contains(f.log.String(), `"reason":"not_configured"`) {
		t.Fatalf("log = %s", f.log)
	}
}

func TestRequestEnvelope(t *testing.T) {
	f := newServerFixture(nil)
	many := make([]Message, MaxMessages+1)
	for i := range many {
		many[i] = fcmMsg(fmt.Sprintf("t%d", i))
	}
	big := fcmMsg("t")
	big.Title = strings.Repeat("x", MaxBodyBytes)
	for name, c := range map[string]struct {
		body any
		code int
	}{
		"empty":         {req(), 400},
		"too many":      {req(many...), 400},
		"unknown field": {`{"messages":[],"extra":1}`, 400},
		"not json":      {"hello", 400},
		"too large":     {req(big), 413},
	} {
		rec, _ := f.push(t, peer, "", c.body)
		if rec.Code != c.code {
			t.Errorf("%s: %d %s; want %d", name, rec.Code, rec.Body, c.code)
		}
	}
	if f.fcm.count() != 0 {
		t.Fatal("a rejected request reached the sender")
	}
	for _, c := range []struct {
		method, path string
		code         int
	}{{"GET", "/v1/push", 405}, {"POST", "/v2/push", 404}} {
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.code {
			t.Errorf("%s %s = %d; want %d", c.method, c.path, rec.Code, c.code)
		}
	}
}

func TestTokenRateLimit(t *testing.T) {
	f := newServerFixture(nil)
	msgs := make([]Message, 31)
	for i := range msgs {
		msgs[i] = fcmMsg("same")
	}
	_, resp := f.push(t, peer, "", req(msgs...))
	if got := results(resp); got != strings.Repeat("ok,", 30)+"rate_limited" {
		t.Fatalf("results = %s", got)
	}
	f.clk.Advance(2 * time.Second)
	if _, resp := f.push(t, peer, "", req(fcmMsg("same"), fcmMsg("same"))); results(resp) != "ok,rate_limited" {
		t.Fatalf("after 2 s: %s", results(resp))
	}
}

func TestAddressRateLimit(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	f := newServerFixture(func(o *Options) { o.IPPerMinute = 5; o.TrustedProxies = trusted })
	six := req(fcmMsg("a"), fcmMsg("b"), fcmMsg("c"), fcmMsg("d"), fcmMsg("e"), fcmMsg("f"))
	if _, resp := f.push(t, "10.0.0.2:1000", "198.51.100.7, 10.0.0.3", six); results(resp) != "ok,ok,ok,ok,ok,rate_limited" {
		t.Fatalf("behind the proxy: %s", results(resp))
	}
	if _, resp := f.push(t, "10.0.0.2:1000", "198.51.100.8", req(fcmMsg("g"))); results(resp) != "ok" {
		t.Fatalf("another client behind the proxy: %s", results(resp))
	}
	// An untrusted peer cannot pick its address with X-Forwarded-For.
	if _, resp := f.push(t, "203.0.113.1:1000", "198.51.100.7", req(fcmMsg("h"))); results(resp) != "ok" {
		t.Fatalf("untrusted peer: %s", results(resp))
	}
	for remote, want := range map[string]string{
		"203.0.113.1:1": "203.0.113.1",
		"10.0.0.2:1":    "10.0.0.2", // trusted, but no header
	} {
		r := httptest.NewRequest("POST", "/v1/push", nil)
		r.RemoteAddr = remote
		if got := f.srv.clientIP(r); got != want {
			t.Errorf("clientIP(%s) = %s; want %s", remote, got, want)
		}
	}
}

// p4-01 preflight B4: IPv6 clients share one address budget per /64, as
// the hub's public limiters do (D20).
func TestAddressRateLimitIPv6Per64(t *testing.T) {
	f := newServerFixture(func(o *Options) { o.IPPerMinute = 2 })
	if _, resp := f.push(t, "[2001:db8:1:2::1]:1000", "", req(fcmMsg("a"))); results(resp) != "ok" {
		t.Fatalf("first address: %s", results(resp))
	}
	if _, resp := f.push(t, "[2001:db8:1:2:ffff::9]:1000", "", req(fcmMsg("b"), fcmMsg("c"))); results(resp) != "ok,rate_limited" {
		t.Fatalf("same /64: %s", results(resp))
	}
	if _, resp := f.push(t, "[2001:db8:1:3::1]:1000", "", req(fcmMsg("d"))); results(resp) != "ok" {
		t.Fatalf("another /64: %s", results(resp))
	}
	for in, want := range map[string]string{
		"192.0.2.1":            "192.0.2.1",
		"::ffff:192.0.2.1":     "192.0.2.1",
		"2001:db8:1:2::1":      "2001:db8:1:2::/64",
		"fe80::1%eth0":         "fe80::/64",
		"not-an-address":       "not-an-address",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64",
	} {
		if got := addrKey(in); got != want {
			t.Errorf("addrKey(%s) = %s; want %s", in, got, want)
		}
	}
}

// p4-01 preflight B4: a full table of address buckets fails closed.
func TestFullLimiterTableRefuses(t *testing.T) {
	f := newServerFixture(nil)
	f.srv.ips.maxKeys = 1
	if _, resp := f.push(t, "198.51.100.1:1", "", req(fcmMsg("a"))); results(resp) != "ok" {
		t.Fatalf("first client: %s", results(resp))
	}
	if _, resp := f.push(t, "198.51.100.2:1", "", req(fcmMsg("b"))); results(resp) != "rate_limited" {
		t.Fatalf("client arriving at a full table: %s", results(resp))
	}
	if f.fcm.count() != 1 {
		t.Fatalf("sends = %d; want 1", f.fcm.count())
	}
	if !strings.Contains(f.log.String(), `"msg":"push_limited","reason":"address","count":1`) {
		t.Fatalf("log = %s", f.log)
	}
}

func TestLogsCarryNoContent(t *testing.T) {
	f := newServerFixture(nil)
	tok := "fcm-token-SECRET-TOKEN"
	f.fcm.errFor[tok] = NewProviderError(500, "INTERNAL", nil)
	m := fcmMsg(tok)
	m.Title, m.Body, m.CollapseKey = "SECRET-TITLE-7f3", "SECRET-BODY-9a1", "SECRET-CK"
	m.Data = map[string]string{"alert_id": "SECRET-DATA-55"}
	odd := fcmMsg("x")
	odd.Provider = "SECRET-PROVIDER"
	f.fcm.errFor["slow"] = errors.New("Post \"https://fcm.googleapis.com/v1/projects/p/messages:send\": SECRET-TRANSPORT")
	f.push(t, peer, "", req(m, odd, fcmMsg("slow")))
	log := f.log.String()
	if strings.Contains(log, "SECRET") {
		t.Fatalf("log leaks content:\n%s", log)
	}
	for _, want := range []string{`"token":"` + TokenTag(tok) + `"`, `"provider":"unknown"`, `"reason":"INTERNAL"`, `"reason":"transport"`, `"result":"provider_error"`} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %s:\n%s", want, log)
		}
	}
}

// A provider error code that is not a plain word is not echoed to the log.
func TestLogsDropOddReasons(t *testing.T) {
	f := newServerFixture(nil)
	f.fcm.errFor["a"] = NewProviderError(400, "Bad token SECRET-abc", nil)
	f.push(t, peer, "", req(fcmMsg("a")))
	if log := f.log.String(); strings.Contains(log, "SECRET") || !strings.Contains(log, `"reason":"other"`) {
		t.Fatalf("log = %s", log)
	}
}

// Run with -race: requests and their sends run concurrently and share the
// limiters, the senders and the logger.
func TestConcurrentRequests(t *testing.T) {
	f := newServerFixture(func(o *Options) { o.Workers = 4 })
	var wg sync.WaitGroup
	for c := 0; c < 8; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			msgs := make([]Message, 20)
			for i := range msgs {
				msgs[i] = fcmMsg(fmt.Sprintf("c%d-t%d", c, i%5))
			}
			rec := httptest.NewRecorder()
			raw, _ := json.Marshal(req(msgs...))
			r := httptest.NewRequest("POST", "/v1/push", bytes.NewReader(raw))
			r.RemoteAddr = fmt.Sprintf("192.0.2.%d:1", c+1)
			f.h.ServeHTTP(rec, r)
			if rec.Code != 200 {
				t.Errorf("client %d: %d %s", c, rec.Code, rec.Body)
			}
		}(c)
	}
	wg.Wait()
	if f.fcm.count() != 160 {
		t.Fatalf("sends = %d; want 160", f.fcm.count())
	}
}

// Every send of a request shares one deadline, SendTimeout after the
// request arrived. (The deadline is wall-clock time: context.WithTimeout
// does not read the injected clock.)
func TestSendTimeout(t *testing.T) {
	const timeout = 7 * time.Second
	var mu sync.Mutex
	var deadlines []time.Time
	record := senderFunc(func(ctx context.Context, _ *Message) error {
		d, ok := ctx.Deadline()
		if !ok {
			return errors.New("no deadline")
		}
		mu.Lock()
		deadlines = append(deadlines, d)
		mu.Unlock()
		return nil
	})
	f := newServerFixture(func(o *Options) { o.Senders[ProviderFCM] = record; o.SendTimeout = timeout })
	before := time.Now()
	_, resp := f.push(t, peer, "", req(fcmMsg("a"), fcmMsg("b")))
	after := time.Now()
	if results(resp) != "ok,ok" || len(deadlines) != 2 {
		t.Fatalf("results = %s, %d deadlines", results(resp), len(deadlines))
	}
	if !deadlines[0].Equal(deadlines[1]) {
		t.Fatalf("deadlines differ: %v, %v", deadlines[0], deadlines[1])
	}
	if d := deadlines[0]; d.Before(before.Add(timeout)) || d.After(after.Add(timeout)) {
		t.Fatalf("deadline %v not within [%v, %v]", d, before.Add(timeout), after.Add(timeout))
	}
}

// A panicking sender costs its message a provider_error, not the process;
// the panic value (which may hold anything) is not logged.
func TestSenderPanicIsContained(t *testing.T) {
	f := newServerFixture(func(o *Options) {
		o.Senders[ProviderFCM] = senderFunc(func(_ context.Context, m *Message) error {
			if m.Token == "bad" {
				panic("SECRET-PANIC " + m.Token)
			}
			return nil
		})
	})
	_, resp := f.push(t, peer, "", req(fcmMsg("bad"), fcmMsg("good")))
	if got := results(resp); got != "provider_error,ok" {
		t.Fatalf("results = %s", got)
	}
	log := f.log.String()
	if strings.Contains(log, "SECRET") || !strings.Contains(log, `"reason":"panic"`) || !strings.Contains(log, `"token":"`+TokenTag("bad")+`"`) ||
		!strings.Contains(log, `"panic_type":"string"`) {
		t.Fatalf("log = %s", log)
	}
}

type panicSecret struct{ token string }

// Only the panic value's type name is logged, for a value of any type,
// including an error whose text holds the token, and panic(nil).
func TestSenderPanicLogsOnlyTheType(t *testing.T) {
	for _, c := range []struct {
		value any
		want  string
	}{
		{errors.New("SECRET-ERR"), `"panic_type":"*errors.errorString"`},
		{panicSecret{"SECRET-VAL"}, `"panic_type":"relay.panicSecret"`},
		{nil, `"panic_type":"*runtime.PanicNilError"`},
	} {
		f := newServerFixture(func(o *Options) {
			o.Senders[ProviderFCM] = senderFunc(func(context.Context, *Message) error { panic(c.value) })
		})
		_, resp := f.push(t, peer, "", req(fcmMsg("bad")))
		log := f.log.String()
		if results(resp) != "provider_error" || strings.Contains(log, "SECRET") || !strings.Contains(log, c.want) {
			t.Errorf("panic(%T): results %s, log %s", c.value, results(resp), log)
		}
	}
}

type senderFunc func(context.Context, *Message) error

func (f senderFunc) Send(ctx context.Context, m *Message) error { return f(ctx, m) }

func TestHealthz(t *testing.T) {
	f := newServerFixture(func(o *Options) { delete(o.Senders, ProviderAPNs) })
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	var body struct {
		Status    string          `json:"status"`
		Version   string          `json:"version"`
		Providers map[string]bool `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 200 || body.Status != "ok" ||
		body.Version == "" || body.Providers["apns"] || !body.Providers["fcm"] {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// A trusted proxy that appends its own X-Forwarded-For line (HAProxy's
// option forwardfor) puts the real client in the last line; the client's
// own first line must not choose its address (review Important 1).
func TestClientIPJoinsHeaderLines(t *testing.T) {
	f := newServerFixture(func(o *Options) { o.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")} })
	r := httptest.NewRequest("POST", "/v1/push", nil)
	r.RemoteAddr = "10.0.0.2:1000"
	r.Header.Add("X-Forwarded-For", "203.0.113.99")
	r.Header.Add("X-Forwarded-For", "198.51.100.7, 10.0.0.3")
	if got := f.srv.clientIP(r); got != "198.51.100.7" {
		t.Fatalf("clientIP = %s; want 198.51.100.7", got)
	}
}

// Strict decoding also refuses data after the first JSON value, and a body
// over the cap is 413 even when its first value ends below the cap.
func TestRequestTrailingData(t *testing.T) {
	f := newServerFixture(nil)
	one, _ := json.Marshal(req(fcmMsg("a")))
	for name, c := range map[string]struct {
		body string
		code int
	}{
		"junk":        {string(one) + " junk", 400},
		"second":      {string(one) + string(one), 400},
		"padded":      {string(one) + strings.Repeat(" ", MaxBodyBytes), 413},
		"newline end": {string(one) + "\n", 200},
	} {
		rec, _ := f.push(t, peer, "", c.body)
		if rec.Code != c.code {
			t.Errorf("%s: %d %s; want %d", name, rec.Code, rec.Body, c.code)
		}
	}
	if f.fcm.count() != 1 {
		t.Fatalf("sends = %d; want 1 (only the clean request)", f.fcm.count())
	}
}

// Malformed messages spend the address budget too, and messages refused by
// the address limit are logged as at most one summary line a second, so an
// anonymous client cannot make the relay write unbounded logs.
func TestMalformedSpendAddressBudget(t *testing.T) {
	f := newServerFixture(func(o *Options) { o.IPPerMinute = 3 })
	bad := fcmMsg("a b")
	if _, resp := f.push(t, peer, "", req(bad, bad, bad, fcmMsg("ok"))); results(resp) != "invalid_token,invalid_token,invalid_token,rate_limited" {
		t.Fatalf("results = %s", results(resp))
	}
	if f.fcm.count() != 0 {
		t.Fatalf("sends = %d", f.fcm.count())
	}
	for i := 0; i < 50; i++ {
		f.push(t, peer, "", req(bad, bad, bad, bad, bad))
	}
	if n := strings.Count(f.log.String(), "\n"); n != 4 {
		t.Fatalf("%d log lines; want 3 invalid + 1 summary:\n%s", n, f.log)
	}
	if !strings.Contains(f.log.String(), `"msg":"push_limited","reason":"address","count":1`) {
		t.Fatalf("log = %s", f.log)
	}
	f.clk.Advance(time.Second)
	f.push(t, peer, "", req(bad))
	if !strings.Contains(f.log.String(), `"msg":"push_limited","reason":"address","count":251`) {
		t.Fatalf("the second summary does not count the dropped lines:\n%s", f.log)
	}
}
