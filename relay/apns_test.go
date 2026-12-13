package relay

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

type apnsCall struct {
	proto  int
	path   string
	header http.Header
	body   map[string]any
}

type apnsFixture struct {
	a   *APNs
	clk *clock.Fake
	pub *ecdsa.PublicKey
	srv *httptest.Server

	mu     sync.Mutex
	calls  []apnsCall
	status int
	reason string
}

func newAPNsFixture(t *testing.T) *apnsFixture {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f := &apnsFixture{clk: clock.NewFake(time.Unix(1_790_000_000, 0)), pub: &key.PublicKey, status: 200}
	f.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		f.calls = append(f.calls, apnsCall{proto: r.ProtoMajor, path: r.URL.Path, header: r.Header.Clone(), body: body})
		status, reason := f.status, f.reason
		f.mu.Unlock()
		w.Header().Set("apns-id", "6C4DC1E6-0D9E-4AE2-9F11-8C1A2D7B2C3E")
		w.WriteHeader(status)
		if status != 200 {
			_, _ = w.Write([]byte(`{"reason":"` + reason + `"}`))
		}
	}))
	f.srv.EnableHTTP2 = true
	f.srv.StartTLS()
	t.Cleanup(f.srv.Close)
	f.a = NewAPNs(APNsConfig{
		KeyID: "KEYID12345", TeamID: "TEAMID1234", Topic: DefaultAPNsTopic, Key: key,
		Client: f.srv.Client(), ProductionURL: f.srv.URL, SandboxURL: f.srv.URL + "/sandbox",
	}, f.clk)
	return f
}

func (f *apnsFixture) respond(status int, reason string) {
	f.mu.Lock()
	f.status, f.reason = status, reason
	f.mu.Unlock()
}

func (f *apnsFixture) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *apnsFixture) last(t *testing.T) apnsCall {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		t.Fatal("APNs received nothing")
	}
	return f.calls[len(f.calls)-1]
}

func (f *apnsFixture) jwt(t *testing.T) string {
	t.Helper()
	auth := f.last(t).header.Get("Authorization")
	if !strings.HasPrefix(auth, "bearer ") {
		t.Fatalf("authorization = %q", auth)
	}
	return strings.TrimPrefix(auth, "bearer ")
}

func apnsMessage(severity string) *Message {
	return &Message{Provider: ProviderAPNs, Token: strings.ToUpper(hexToken), Env: "production", Title: "[CRITICAL] nas offline",
		Body: "No report for 120 s", Severity: severity, CollapseKey: "alert-9",
		Data: map[string]string{"alert_id": "9", "hub": "hub-1", "event": "fired"}}
}

func TestAPNsRequest(t *testing.T) {
	f := newAPNsFixture(t)
	if err := f.a.Send(context.Background(), apnsMessage("critical")); err != nil {
		t.Fatal(err)
	}
	c := f.last(t)
	if c.proto != 2 || c.path != "/3/device/"+hexToken {
		t.Fatalf("HTTP/%d %s", c.proto, c.path)
	}
	want := map[string]string{
		"Apns-Topic":       "com.tsix2019.omniviewplus",
		"Apns-Push-Type":   "alert",
		"Apns-Priority":    "10",
		"Apns-Expiration":  strconv.FormatInt(f.clk.Now().Add(time.Hour).Unix(), 10),
		"Apns-Collapse-Id": "alert-9",
		"Content-Type":     "application/json",
	}
	for k, v := range want {
		if got := c.header.Get(k); got != v {
			t.Errorf("%s = %q; want %q", k, got, v)
		}
	}
	h, claims := verifyES256(t, f.pub, f.jwt(t))
	if len(h) != 2 || h["alg"] != "ES256" || h["kid"] != "KEYID12345" ||
		len(claims) != 2 || claims["iss"] != "TEAMID1234" || claims["iat"] != float64(f.clk.Now().Unix()) {
		t.Fatalf("JWT header %v claims %v", h, claims)
	}
	aps, _ := c.body["aps"].(map[string]any)
	alert, _ := aps["alert"].(map[string]any)
	if alert["title"] != "[CRITICAL] nas offline" || alert["body"] != "No report for 120 s" || aps["sound"] != "default" ||
		aps["interruption-level"] != "time-sensitive" || aps["thread-id"] != "hub-1" || aps["category"] != APNsCategoryFired {
		t.Fatalf("aps = %v", aps)
	}
	if c.body["alert_id"] != "9" || c.body["hub"] != "hub-1" || c.body["event"] != "fired" || aps["alert_id"] != nil {
		t.Fatalf("custom keys must sit next to aps: %v", c.body)
	}
}

func TestAPNsSeverityAndEnvironment(t *testing.T) {
	f := newAPNsFixture(t)
	for sev, want := range map[string][2]string{"info": {"passive", "5"}, "warning": {"active", "10"}, "": {"active", "10"}} {
		m := apnsMessage(sev)
		m.Data["event"] = "resolved"
		if err := f.a.Send(context.Background(), m); err != nil {
			t.Fatal(err)
		}
		c := f.last(t)
		aps := c.body["aps"].(map[string]any)
		if aps["interruption-level"] != want[0] || c.header.Get("Apns-Priority") != want[1] || aps["category"] != nil {
			t.Errorf("severity %q: level %v, priority %q, category %v", sev, aps["interruption-level"], c.header.Get("Apns-Priority"), aps["category"])
		}
	}
	m := apnsMessage("warning")
	m.Env, m.CollapseKey = "sandbox", ""
	if err := f.a.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if c := f.last(t); c.path != "/sandbox/3/device/"+hexToken || c.header.Get("Apns-Collapse-Id") != "" {
		t.Fatalf("sandbox: %s, collapse %q", c.path, c.header.Get("Apns-Collapse-Id"))
	}
}

func TestAPNsErrors(t *testing.T) {
	f := newAPNsFixture(t)
	for _, c := range []struct {
		status    int
		reason    string
		invalid   bool
		throttled bool
	}{
		{400, "BadDeviceToken", true, false},
		// A topic mismatch means the relay is misconfigured, not that the
		// token is dead: the hub must keep it (P4-k).
		{400, "DeviceTokenNotForTopic", false, false},
		{410, "Unregistered", true, false},
		{410, "ExpiredToken", true, false},
		{410, "SomeNewReason", true, false}, // any 410 retires the token
		{403, "InvalidProviderToken", false, false},
		{429, "TooManyProviderTokenUpdates", false, false}, // our fault, not the token's
		{429, "TooManyRequests", false, true},
		{400, "BadCollapseId", false, false},
		{500, "InternalServerError", false, false},
	} {
		f.respond(c.status, c.reason)
		err := f.a.Send(context.Background(), apnsMessage("warning"))
		var pe *ProviderError
		if !errors.As(err, &pe) || pe.Status != c.status || pe.Reason != c.reason ||
			errors.Is(err, ErrInvalidToken) != c.invalid || errors.Is(err, ErrThrottled) != c.throttled {
			t.Errorf("%d %s: err = %v", c.status, c.reason, err)
		}
	}

	f.respond(200, "")
	big := apnsMessage("warning")
	big.Body = strings.Repeat("x", 5000)
	before := f.count()
	var pe *ProviderError
	if err := f.a.Send(context.Background(), big); !errors.As(err, &pe) || pe.Reason != "PayloadTooLarge" || f.count() != before {
		t.Fatalf("oversized payload: err = %v, %d requests", err, f.count()-before)
	}

	f.srv.Close()
	err := f.a.Send(context.Background(), apnsMessage("warning"))
	if err == nil || strings.Contains(strings.ToLower(err.Error()), hexToken) {
		t.Fatalf("transport error = %v; want an error without the device token", err)
	}
}

func TestAPNsProviderTokenLifetime(t *testing.T) {
	f := newAPNsFixture(t)
	send := func() string {
		t.Helper()
		_ = f.a.Send(context.Background(), apnsMessage("warning")) // the 403 below is expected
		return f.jwt(t)
	}
	first := send()
	if send() != first {
		t.Fatal("token not reused right away")
	}
	f.clk.Advance(49 * time.Minute)
	if send() != first {
		t.Fatal("token not reused after 49 minutes")
	}
	f.clk.Advance(2 * time.Minute)
	second := send()
	if second == first {
		t.Fatal("token not refreshed after 51 minutes")
	}
	if _, c := verifyES256(t, f.pub, second); c["iat"] != float64(f.clk.Now().Unix()) {
		t.Fatalf("iat = %v", c["iat"])
	}

	// APNs calls the token expired: refresh, but never within 20 minutes of the last one.
	f.clk.Advance(5 * time.Minute)
	f.respond(403, "ExpiredProviderToken")
	send()
	f.respond(200, "")
	if send() != second {
		t.Fatal("refreshed within 20 minutes")
	}
	f.clk.Advance(16 * time.Minute)
	third := send()
	if third == second {
		t.Fatal("stale token kept after 21 minutes")
	}

	// InvalidProviderToken marks the token stale the same way.
	f.respond(403, "InvalidProviderToken")
	send()
	f.respond(200, "")
	if send() != third {
		t.Fatal("refreshed within 20 minutes of an InvalidProviderToken")
	}
	f.clk.Advance(20 * time.Minute)
	if send() == third {
		t.Fatal("token not refreshed 20 minutes after an InvalidProviderToken")
	}
}

// NewHTTP2Client keeps HTTP/2 although it sets its own TLS config: APNs
// accepts nothing else.
func TestNewHTTP2ClientNegotiatesHTTP2(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strconv.Itoa(r.ProtoMajor))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	c := NewHTTP2Client()
	tr := c.Transport.(*http.Transport)
	if tr.TLSClientConfig == nil || tr.TLSClientConfig.MinVersion != tls.VersionTLS12 || c.Timeout <= 0 {
		t.Fatalf("TLS config %+v, timeout %v", tr.TLSClientConfig, c.Timeout)
	}
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	tr.TLSClientConfig.RootCAs = pool // trust the test server, nothing else changes
	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.ProtoMajor != 2 || string(body) != "2" {
		t.Fatalf("client HTTP/%d, server saw HTTP/%s", resp.ProtoMajor, body)
	}
}

// The payload is not HTML-escaped: "<" stays one byte instead of six, so a
// body within Check's limits fits APNs' 4096 bytes.
func TestAPNsPayloadIsNotHTMLEscaped(t *testing.T) {
	f := newAPNsFixture(t)
	m := apnsMessage("warning")
	m.Title, m.Body = "a<b & c>d", strings.Repeat("<&>", 340)
	if err := f.a.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	alert := f.last(t).body["aps"].(map[string]any)["alert"].(map[string]any)
	if alert["title"] != m.Title || alert["body"] != m.Body {
		t.Fatalf("alert = %v", alert)
	}
}

// A key that is not P-256 fails with a fixed error instead of panicking,
// and nothing is sent.
func TestAPNsRejectsANonP256Key(t *testing.T) {
	f := newAPNsFixture(t)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	a := NewAPNs(APNsConfig{KeyID: "K", TeamID: "T", Key: p384, Client: f.srv.Client(), ProductionURL: f.srv.URL}, f.clk)
	err := a.Send(context.Background(), apnsMessage("warning"))
	if err == nil || err.Error() != errAPNsKey.Error() || f.count() != 0 {
		t.Fatalf("err = %v, %d requests", err, f.count())
	}
}
