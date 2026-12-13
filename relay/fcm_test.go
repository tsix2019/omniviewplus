package relay

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

type fcmCall struct {
	auth string
	raw  []byte
	body map[string]any
}

type fcmFixture struct {
	f   *FCM
	clk *clock.Fake
	pub *rsa.PublicKey

	mu          sync.Mutex
	tokenCalls  []url.Values
	sends       []fcmCall
	tokenStatus int
	sendStatus  int
	sendBody    string

	gate    chan struct{} // when set, the token endpoint waits for it to close
	entered chan struct{} // signalled when a token request reaches the gate
}

func serviceAccountJSON(t *testing.T, key any) []byte {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "proj-1", "private_key_id": "key-1",
		"private_key": string(pemPKCS8(t, key)), "client_email": "relay@proj-1.iam.gserviceaccount.com",
		"client_id": "1234", "token_uri": "https://oauth2.googleapis.com/token",
	})
	return raw
}

func newFCMFixture(t *testing.T) *fcmFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	sa, parsed, err := ParseServiceAccount(serviceAccountJSON(t, key))
	if err != nil {
		t.Fatal(err)
	}
	fx := &fcmFixture{clk: clock.NewFake(time.Unix(1_790_000_000, 0)), pub: &key.PublicKey, tokenStatus: 200, sendStatus: 200, sendBody: `{"name":"projects/proj-1/messages/0:1"}`}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			http.Error(w, "content type", 400)
			return
		}
		_ = r.ParseForm()
		fx.mu.Lock()
		gate, entered := fx.gate, fx.entered
		fx.mu.Unlock()
		if gate != nil {
			entered <- struct{}{}
			<-gate
		}
		fx.mu.Lock()
		fx.tokenCalls = append(fx.tokenCalls, r.PostForm)
		n, status := len(fx.tokenCalls), fx.tokenStatus
		fx.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status == 200 {
			_, _ = w.Write([]byte(`{"access_token":"ya29.n` + strconv.Itoa(n) + `","expires_in":3600,"token_type":"Bearer"}`))
		} else {
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Invalid JWT Signature."}`))
		}
	})
	mux.HandleFunc("POST /v1/projects/proj-1/messages:send", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		fx.mu.Lock()
		fx.sends = append(fx.sends, fcmCall{auth: r.Header.Get("Authorization"), raw: raw, body: body})
		status, reply := fx.sendStatus, fx.sendBody
		fx.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	fx.f = NewFCM(FCMConfig{Account: sa, Key: parsed, Client: srv.Client(), TokenURL: srv.URL + "/token", BaseURL: srv.URL}, fx.clk)
	return fx
}

func (fx *fcmFixture) set(tokenStatus, sendStatus int, sendBody string) {
	fx.mu.Lock()
	fx.tokenStatus, fx.sendStatus, fx.sendBody = tokenStatus, sendStatus, sendBody
	fx.mu.Unlock()
}

func (fx *fcmFixture) tokenAt(i int) url.Values {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	return fx.tokenCalls[i]
}

func (fx *fcmFixture) sendAt(i int) fcmCall {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	return fx.sends[i]
}

func (fx *fcmFixture) counts() (tokens, sends int) {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	return len(fx.tokenCalls), len(fx.sends)
}

func fcmAlert(severity string) *Message {
	return &Message{Provider: ProviderFCM, Token: "dQw4w9WgXcQ:APA91b-token", Title: "[CRITICAL] nas offline", Body: "No report",
		Severity: severity, CollapseKey: "alert-9", Data: map[string]string{"alert_id": "9", "hub": "hub-1", "event": "fired"}}
}

func TestFCMRequest(t *testing.T) {
	fx := newFCMFixture(t)
	if err := fx.f.Send(context.Background(), fcmAlert("critical")); err != nil {
		t.Fatal(err)
	}
	form := fx.tokenAt(0)
	if form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
		t.Fatalf("grant_type = %q", form.Get("grant_type"))
	}
	h, c := verifyRS256(t, fx.pub, form.Get("assertion"))
	now := float64(fx.clk.Now().Unix())
	if h["alg"] != "RS256" || h["typ"] != "JWT" || h["kid"] != "key-1" {
		t.Fatalf("JWT header %v", h)
	}
	if c["iss"] != "relay@proj-1.iam.gserviceaccount.com" || c["scope"] != FCMScope || c["aud"] != GoogleTokenURL ||
		c["iat"] != now || c["exp"] != now+3600 {
		t.Fatalf("JWT claims %v", c)
	}

	call := fx.sendAt(0)
	if call.auth != "Bearer ya29.n1" {
		t.Fatalf("Authorization = %q", call.auth)
	}
	msg := call.body["message"].(map[string]any)
	n := msg["notification"].(map[string]any)
	data := msg["data"].(map[string]any)
	android := msg["android"].(map[string]any)
	an := android["notification"].(map[string]any)
	if msg["token"] != "dQw4w9WgXcQ:APA91b-token" || n["title"] != "[CRITICAL] nas offline" || n["body"] != "No report" {
		t.Fatalf("message = %v", msg)
	}
	if data["alert_id"] != "9" || data["hub"] != "hub-1" || data["event"] != "fired" || data["severity"] != "critical" {
		t.Fatalf("data = %v", data)
	}
	if android["priority"] != "HIGH" || android["ttl"] != "3600s" || android["collapse_key"] != "alert-9" ||
		an["channel_id"] != AndroidChannelCritical || an["tag"] != "alert-9" {
		t.Fatalf("android = %v", android)
	}
}

func TestFCMLowSeverity(t *testing.T) {
	fx := newFCMFixture(t)
	m := fcmAlert("info")
	m.CollapseKey = ""
	if err := fx.f.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	android := fx.sendAt(0).body["message"].(map[string]any)["android"].(map[string]any)
	an := android["notification"].(map[string]any)
	if android["priority"] != "NORMAL" || an["channel_id"] != AndroidChannelAlerts || android["collapse_key"] != nil || an["tag"] != nil {
		t.Fatalf("android = %v", android)
	}
}

func TestFCMAccessTokenIsCached(t *testing.T) {
	fx := newFCMFixture(t)
	ctx := context.Background()
	_ = fx.f.Send(ctx, fcmAlert("warning"))
	_ = fx.f.Send(ctx, fcmAlert("warning"))
	if tokens, sends := fx.counts(); tokens != 1 || sends != 2 {
		t.Fatalf("%d token calls for %d sends; want 1", tokens, sends)
	}
	fx.clk.Advance(54 * time.Minute)
	_ = fx.f.Send(ctx, fcmAlert("warning"))
	if tokens, _ := fx.counts(); tokens != 1 {
		t.Fatal("refreshed more than 5 minutes before expiry")
	}
	fx.clk.Advance(time.Minute)
	_ = fx.f.Send(ctx, fcmAlert("warning"))
	if tokens, _ := fx.counts(); tokens != 2 || fx.sendAt(3).auth != "Bearer ya29.n2" {
		t.Fatalf("token calls = %d, last auth %q", tokens, fx.sendAt(3).auth)
	}
}

func fcmError(code int, status, errorCode string) string {
	details := ""
	if errorCode != "" {
		details = `,"details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"` + errorCode + `"}]`
	}
	return `{"error":{"code":` + strconv.Itoa(code) + `,"message":"m","status":"` + status + `"` + details + `}}`
}

func TestFCMErrors(t *testing.T) {
	fx := newFCMFixture(t)
	for _, c := range []struct {
		status            int
		body              string
		reason            string
		invalid, throttle bool
	}{
		{404, fcmError(404, "NOT_FOUND", "UNREGISTERED"), "UNREGISTERED", true, false},
		// A sender mismatch means the relay's service account belongs to
		// another project: a misconfiguration, so the hub keeps the token (P4-k).
		{403, fcmError(403, "PERMISSION_DENIED", "SENDER_ID_MISMATCH"), "SENDER_ID_MISMATCH", false, false},
		{400, fcmError(400, "INVALID_ARGUMENT", "INVALID_ARGUMENT"), "INVALID_ARGUMENT", false, false},
		{429, fcmError(429, "RESOURCE_EXHAUSTED", "QUOTA_EXCEEDED"), "QUOTA_EXCEEDED", false, true},
		{404, fcmError(404, "NOT_FOUND", ""), "NOT_FOUND", false, false},
		{503, fcmError(503, "UNAVAILABLE", "UNAVAILABLE"), "UNAVAILABLE", false, false},
	} {
		fx.set(200, c.status, c.body)
		err := fx.f.Send(context.Background(), fcmAlert("warning"))
		var pe *ProviderError
		if !errors.As(err, &pe) || pe.Status != c.status || pe.Reason != c.reason ||
			errors.Is(err, ErrInvalidToken) != c.invalid || errors.Is(err, ErrThrottled) != c.throttle {
			t.Errorf("%d %s: err = %v", c.status, c.reason, err)
		}
	}

	// 401 drops the cached access token.
	before, _ := fx.counts()
	fx.set(200, 401, fcmError(401, "UNAUTHENTICATED", "THIRD_PARTY_AUTH_ERROR"))
	_ = fx.f.Send(context.Background(), fcmAlert("warning"))
	fx.set(200, 200, `{"name":"x"}`)
	if err := fx.f.Send(context.Background(), fcmAlert("warning")); err != nil {
		t.Fatal(err)
	}
	if after, _ := fx.counts(); after != before+1 {
		t.Fatalf("token calls %d -> %d; want one more after a 401", before, after)
	}
}

func TestFCMTokenEndpointFailure(t *testing.T) {
	fx := newFCMFixture(t)
	fx.set(400, 200, `{"name":"x"}`)
	err := fx.f.Send(context.Background(), fcmAlert("warning"))
	var pe *ProviderError
	if !errors.As(err, &pe) || pe.Reason != "oauth_token" {
		t.Fatalf("err = %v", err)
	}
	if _, sends := fx.counts(); sends != 0 {
		t.Fatal("sent without an access token")
	}
}

func TestParseServiceAccount(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	sa, parsed, err := ParseServiceAccount(serviceAccountJSON(t, key))
	if err != nil || sa.ProjectID != "proj-1" || sa.ClientEmail != "relay@proj-1.iam.gserviceaccount.com" || sa.PrivateKeyID != "key-1" || !parsed.Equal(key) {
		t.Fatalf("ParseServiceAccount = %+v, %v", sa, err)
	}
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	var m map[string]string
	_ = json.Unmarshal(serviceAccountJSON(t, key), &m)
	for name, mutate := range map[string]func(map[string]string){
		"wrong type": func(m map[string]string) { m["type"] = "authorized_user" },
		"no project": func(m map[string]string) { delete(m, "project_id") },
		"no email":   func(m map[string]string) { delete(m, "client_email") },
		"EC key":     func(m map[string]string) { m["private_key"] = string(pemPKCS8(t, ec)) },
	} {
		c := map[string]string{}
		for k, v := range m {
			c[k] = v
		}
		mutate(c)
		raw, _ := json.Marshal(c)
		if _, _, err := ParseServiceAccount(raw); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, _, err := ParseServiceAccount([]byte("{")); err == nil {
		t.Error("broken JSON accepted")
	}
}

// Concurrent sends share one access token exchange.
func TestFCMConcurrentSendsShareOneToken(t *testing.T) {
	fx := newFCMFixture(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fx.f.Send(context.Background(), fcmAlert("warning")); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if tokens, sends := fx.counts(); tokens != 1 || sends != 8 {
		t.Fatalf("%d token calls for %d sends; want 1 for 8", tokens, sends)
	}
}

// Network failures give fixed texts: no URL, token or access token.
func TestFCMTransportErrors(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	sa, parsed, err := ParseServiceAccount(serviceAccountJSON(t, key))
	if err != nil {
		t.Fatal(err)
	}
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"ya29.SECRET","expires_in":3600}`))
	}))
	defer tokens.Close()
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))

	f := NewFCM(FCMConfig{Account: sa, Key: parsed, TokenURL: dead.URL + "/token", BaseURL: dead.URL}, clk)
	if err := f.Send(context.Background(), fcmAlert("warning")); err == nil || err.Error() != "fcm: token request failed" {
		t.Fatalf("token endpoint down: err = %v", err)
	}
	f = NewFCM(FCMConfig{Account: sa, Key: parsed, TokenURL: tokens.URL, BaseURL: dead.URL}, clk)
	if err := f.Send(context.Background(), fcmAlert("warning")); err == nil || err.Error() != "fcm: request failed" {
		t.Fatalf("FCM down: err = %v", err)
	}
}

// After a failed exchange the relay waits 30 s before asking Google again;
// meanwhile every message fails at once with the same provider error.
func TestFCMTokenExchangeBacksOff(t *testing.T) {
	fx := newFCMFixture(t)
	fx.set(400, 200, `{"name":"x"}`)
	failsWithOAuth := func(when string) {
		t.Helper()
		var pe *ProviderError
		if err := fx.f.Send(context.Background(), fcmAlert("warning")); !errors.As(err, &pe) || pe.Reason != "oauth_token" || ResultOf(err).Error != ResultProviderError {
			t.Fatalf("%s: err = %v", when, err)
		}
	}
	for range 3 {
		failsWithOAuth("right after the failure")
	}
	fx.clk.Advance(29 * time.Second)
	failsWithOAuth("after 29 s")
	if tokens, sends := fx.counts(); tokens != 1 || sends != 0 {
		t.Fatalf("%d token calls, %d sends during the back-off; want 1, 0", tokens, sends)
	}
	fx.set(200, 200, `{"name":"x"}`)
	fx.clk.Advance(2 * time.Second)
	if err := fx.f.Send(context.Background(), fcmAlert("warning")); err != nil {
		t.Fatal(err)
	}
	if tokens, _ := fx.counts(); tokens != 2 {
		t.Fatalf("token calls = %d; want 2 after the back-off", tokens)
	}
}

// The exchange is shared and runs under its own context: a waiter whose
// context ends gives up at once, and the caller that started the exchange
// giving up does not cancel it for the others.
func TestFCMTokenExchangeOutlivesItsCaller(t *testing.T) {
	fx := newFCMFixture(t)
	gate, entered := make(chan struct{}), make(chan struct{}, 4)
	fx.mu.Lock()
	fx.gate, fx.entered = gate, entered
	fx.mu.Unlock()
	defer func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
	}()
	within := func(what string, ch <-chan error) error {
		t.Helper()
		select {
		case err := <-ch:
			return err
		case <-time.After(10 * time.Second): // a failure guard, not a wait
			t.Fatalf("%s did not return", what)
			return nil
		}
	}

	ctxA, cancelA := context.WithCancel(context.Background())
	errA := make(chan error, 1)
	go func() { errA <- fx.f.Send(ctxA, fcmAlert("warning")) }()
	<-entered // the exchange is in flight

	ctxB, cancelB := context.WithCancel(context.Background())
	cancelB()
	errB := make(chan error, 1)
	go func() { errB <- fx.f.Send(ctxB, fcmAlert("warning")) }()
	if err := within("a waiter with an ended context", errB); err == nil {
		t.Fatal("a waiter with an ended context succeeded")
	}

	cancelA()
	if err := within("the first caller", errA); err == nil {
		t.Fatal("the first caller succeeded after its context ended")
	}
	errC := make(chan error, 1)
	go func() { errC <- fx.f.Send(context.Background(), fcmAlert("warning")) }()
	close(gate)
	if err := within("a later caller", errC); err != nil {
		t.Fatal(err)
	}
	if tokens, sends := fx.counts(); tokens != 1 || sends != 1 {
		t.Fatalf("%d token calls, %d sends; want 1, 1", tokens, sends)
	}
}

// The FCM body is not HTML-escaped.
func TestFCMBodyIsNotHTMLEscaped(t *testing.T) {
	fx := newFCMFixture(t)
	m := fcmAlert("warning")
	m.Body = "a<b & c>d"
	if err := fx.f.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if raw := string(fx.sendAt(0).raw); !strings.Contains(raw, `"a<b & c>d"`) {
		t.Fatalf("body = %s", raw)
	}
}

// Service account errors are fixed texts: a JSON or key parser error could
// quote bytes of the private key.
func TestParseServiceAccountErrorsAreFixed(t *testing.T) {
	for name, c := range map[string]struct {
		data string
		want string
	}{
		"broken JSON": {`{"type":"service_account","private_key":"SECRET` + "\x01", "relay: service account file is not valid JSON"},
		"bad key":     {`{"type":"service_account","project_id":"p","client_email":"e","private_key":"-----BEGIN PRIVATE KEY-----\nU0VDUkVULUtFWQ==\n-----END PRIVATE KEY-----\n"}`, "relay: the key is not a valid PKCS #8 private key"},
	} {
		if _, _, err := ParseServiceAccount([]byte(c.data)); err == nil || err.Error() != c.want {
			t.Errorf("%s: err = %v; want %q", name, err, c.want)
		}
	}
}

// The shared exchange runs in its own goroutine, outside the server's
// recover: a panic there must become an error, not end the process.
func TestFCMExchangePanicIsContained(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	f := NewFCM(FCMConfig{Account: nil, Key: key, TokenURL: "http://127.0.0.1:1/token"}, clock.NewFake(time.Unix(1_790_000_000, 0)))
	if err := f.Send(context.Background(), fcmAlert("warning")); err == nil || ResultOf(err).Error != ResultProviderError {
		t.Fatalf("err = %v", err)
	}
}
