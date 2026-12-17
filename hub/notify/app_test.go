package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/relay"
)

type appFixture struct {
	t     *testing.T
	ctx   context.Context
	st    *store.Store
	relay *httptest.Server
	ch    *AppChannel

	mu    sync.Mutex
	reqs  []relayRequest
	reply func(req relayRequest) (int, any)
}

func allOK(req relayRequest) (int, any) {
	res := make([]relayResult, len(req.Messages))
	for i := range res {
		res[i].OK = true
	}
	return http.StatusOK, relayResponse{Results: res}
}

func newAppFixture(t *testing.T) *appFixture {
	t.Helper()
	f := &appFixture{t: t, ctx: context.Background(), reply: allOK}
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := store.Open(f.ctx, filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f.st = st
	f.relay = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/push" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.NotFound(w, r)
			return
		}
		var req relayRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.reqs = append(f.reqs, req)
		reply := f.reply
		f.mu.Unlock()
		status, body := reply(req)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(f.relay.Close)
	f.ch = NewAppChannel(st, "")
	return f
}

func (f *appFixture) config(userIDs ...int64) json.RawMessage {
	if userIDs == nil {
		userIDs = []int64{}
	}
	raw, _ := json.Marshal(map[string]any{"user_ids": userIDs, "relay": f.relay.URL + "/"})
	return raw
}

func (f *appFixture) user(name, role, locale string) int64 {
	f.t.Helper()
	id, err := f.st.CreateUser(f.ctx, name, "x", role, false, 1)
	if err != nil {
		f.t.Fatal(err)
	}
	if locale != "" {
		if err := f.st.SetUserLocale(f.ctx, id, locale); err != nil {
			f.t.Fatal(err)
		}
	}
	return id
}

func (f *appFixture) phone(uid int64, provider, token, env, minSev, privacy string) int64 {
	f.t.Helper()
	id, err := f.st.CreateMobileDevice(f.ctx, uid, "phone", "android", "", "h-"+token, "w-"+token, 1)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.st.SetMobilePush(f.ctx, id, store.MobilePush{Provider: provider, Token: token, Env: env, MinSeverity: minSev, Privacy: privacy}); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// take returns the messages the relay received since the last call.
func (f *appFixture) take() (batches []int, msgs []relayMessage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.reqs {
		batches = append(batches, len(r.Messages))
		msgs = append(msgs, r.Messages...)
	}
	f.reqs = nil
	return batches, msgs
}

func tokens(msgs []relayMessage) string {
	var out []string
	for _, m := range msgs {
		out = append(out, m.Token)
	}
	return strings.Join(out, ",")
}

var firedMsg = Message{Event: EventFired, Severity: "critical", Title: "Disk almost full: nas (/data)",
	Body: strings.Repeat("磁", 200), Device: "nas", AlertID: 9, At: time.Unix(1_790_000_000, 0)}

func TestAppValidate(t *testing.T) {
	f := newAppFixture(t)
	if err := f.ch.Validate(json.RawMessage(`{"user_ids":[],"relay":""}`)); err == nil || !strings.HasPrefix(err.Error(), "push relay is not configured") {
		t.Fatalf("no relay anywhere: err = %v", err)
	}
	withDefault := NewAppChannel(f.st, "https://relay.example.com")
	if err := withDefault.Validate(json.RawMessage(`{}`)); err != nil {
		t.Fatalf("built-in relay: %v", err)
	}
	if err := f.ch.Validate(f.config(1, 2)); err != nil {
		t.Fatalf("valid config: %v", err)
	}
	many := make([]int64, 101)
	for i := range many {
		many[i] = int64(i + 1)
	}
	for name, raw := range map[string]string{
		"ftp relay":     `{"relay":"ftp://relay.example.com"}`,
		"zero user id":  `{"user_ids":[0],"relay":"https://r.example.com"}`,
		"duplicate ids": `{"user_ids":[1,1],"relay":"https://r.example.com"}`,
		"unknown field": `{"relay":"https://r.example.com","topic":"x"}`,
		"too many ids":  string(f.config(many...)),
	} {
		if err := f.ch.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := f.ch.Send(f.ctx, json.RawMessage(`{"relay":""}`), firedMsg); !errors.Is(err, errPermanent) {
		t.Fatalf("Send with an invalid config: err = %v; want errPermanent", err)
	}
	if f.ch.Type() != "app" || AppType != "app" {
		t.Fatal("type name")
	}
}

func TestAppFullAndGenericPayloads(t *testing.T) {
	f := newAppFixture(t)
	hub, _ := f.st.HubInstanceID(f.ctx)
	admin := f.user("root", "admin", "")
	alice := f.user("alice", "viewer", "zh-CN")
	bob := f.user("bob", "viewer", "en")
	f.phone(admin, "apns", "aa11", "sandbox", "warning", "full")
	f.phone(alice, "fcm", "alice-tok", "", "info", "generic")
	f.phone(bob, "apns", "bb22", "", "info", "generic")

	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Fatal(err)
	}
	_, msgs := f.take()
	if len(msgs) != 3 {
		t.Fatalf("sent %d messages; want 3", len(msgs))
	}
	full, zh, en := msgs[0], msgs[1], msgs[2]
	wantData := map[string]string{"alert_id": "9", "hub": hub, "event": "fired"}

	if full.Provider != "apns" || full.Token != "aa11" || full.Env != "sandbox" || full.Severity != "critical" ||
		full.Title != "[CRITICAL] Disk almost full: nas (/data)" || full.CollapseKey != "alert-9" || fmt.Sprint(full.Data) != fmt.Sprint(wantData) {
		t.Fatalf("full = %+v", full)
	}
	if utf8.RuneCountInString(full.Body) != 180 || !strings.HasSuffix(full.Body, "…") || !strings.HasPrefix(full.Body, "磁磁") {
		t.Fatalf("full body has %d runes: %q", utf8.RuneCountInString(full.Body), full.Body)
	}

	if zh.Title != "OmniViewPlus" || zh.Body != "有新的告警" || zh.Severity != "" || zh.Env != "" ||
		zh.CollapseKey != "alert-9" || fmt.Sprint(zh.Data) != fmt.Sprint(wantData) {
		t.Fatalf("generic zh-CN = %+v", zh)
	}
	if en.Body != "You have a new alert" || en.Env != "production" {
		t.Fatalf("generic en = %+v", en)
	}
	for _, m := range []relayMessage{zh, en} {
		raw, _ := json.Marshal(m)
		if strings.Contains(string(raw), "nas") || strings.Contains(string(raw), "Disk") || strings.Contains(string(raw), "磁") {
			t.Fatalf("generic push leaks alert content: %s", raw)
		}
	}

	// A message without an alert has no alert_id and no collapse key; an empty body falls back to the device.
	if err := f.ch.Send(f.ctx, f.config(admin), Message{Event: EventTest, Severity: "info", Title: "Test notification", Device: "hub"}); err != nil {
		t.Fatal(err)
	}
	_, msgs = f.take()
	if len(msgs) != 1 || msgs[0].CollapseKey != "" || msgs[0].Data["alert_id"] != "" || msgs[0].Body != "hub" || msgs[0].Data["event"] != "test" {
		t.Fatalf("test message = %+v", msgs)
	}
}

func TestAppChoosesPhones(t *testing.T) {
	f := newAppFixture(t)
	admin := f.user("root", "admin", "")
	viewer := f.user("eve", "viewer", "")
	operator := f.user("op", "operator", "")
	f.phone(admin, "fcm", "A", "", "warning", "full")
	f.phone(viewer, "fcm", "V", "", "critical", "full")
	f.phone(operator, "fcm", "O", "", "info", "full")

	send := func(cfg json.RawMessage, m Message) string {
		t.Helper()
		if err := f.ch.Send(f.ctx, cfg, m); err != nil {
			t.Fatal(err)
		}
		_, msgs := f.take()
		return tokens(msgs)
	}
	warning := Message{Event: EventFired, Severity: "warning", Title: "t", AlertID: 1}
	if got := send(f.config(), warning); got != "A,O" {
		t.Errorf("warning to everyone reached %q; want A,O", got)
	}
	critical := warning
	critical.Severity = "critical"
	if got := send(f.config(viewer), critical); got != "V" {
		t.Errorf("critical to the viewer reached %q; want V", got)
	}
	resolved := warning
	resolved.Event = EventResolved
	if got := send(f.config(), resolved); got != "A,O" {
		t.Errorf("resolved reached %q; want A,O", got)
	}
	if got := send(f.config(), Message{Event: EventSecurity, Severity: "critical", Title: "Login locked"}); got != "A" {
		t.Errorf("security event reached %q; want only the admin's phone", got)
	}
	if got := send(f.config(), Message{Event: EventTest, Severity: "info", Title: "Test"}); got != "A,V,O" {
		t.Errorf("test message reached %q; want every phone", got)
	}
	disabled := true
	if err := f.st.UpdateUserAdmin(f.ctx, operator, nil, &disabled); err != nil {
		t.Fatal(err)
	}
	if got := send(f.config(), warning); got != "A" {
		t.Errorf("with the operator disabled: %q; want A", got)
	}
	// Nothing to send: no request at all.
	if err := f.ch.Send(f.ctx, f.config(viewer), Message{Event: EventFired, Severity: "info", Title: "t"}); err != nil {
		t.Fatal(err)
	}
	if batches, _ := f.take(); len(batches) != 0 {
		t.Fatalf("requests without targets: %v", batches)
	}
}

func TestAppClearsInvalidTokens(t *testing.T) {
	f := newAppFixture(t)
	u := f.user("u", "viewer", "")
	f.phone(u, "apns", "dead01", "", "info", "full")
	f.phone(u, "fcm", "alive", "", "info", "full")
	f.reply = func(req relayRequest) (int, any) {
		return http.StatusOK, relayResponse{Results: []relayResult{{OK: false, Error: "invalid_token"}, {OK: true}}}
	}
	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Fatalf("Send = %v; want nil", err)
	}
	left, err := f.st.ListPushTargets(f.ctx, nil)
	if err != nil || len(left) != 1 || left[0].Token != "alive" {
		t.Fatalf("targets after cleanup = %+v, %v", left, err)
	}

	// Only invalid tokens: nothing to retry.
	f.reply = func(req relayRequest) (int, any) {
		return http.StatusOK, relayResponse{Results: []relayResult{{Error: "invalid_token"}}}
	}
	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Fatalf("only invalid tokens: %v", err)
	}
	if left, _ := f.st.ListPushTargets(f.ctx, nil); len(left) != 0 {
		t.Fatalf("targets = %+v; want none", left)
	}
}

func TestAppErrorsAreRetried(t *testing.T) {
	f := newAppFixture(t)
	u := f.user("u", "viewer", "")
	f.phone(u, "fcm", "one", "", "info", "full")
	f.phone(u, "fcm", "two", "", "info", "full")
	for name, reply := range map[string]func(relayRequest) (int, any){
		"http 503": func(relayRequest) (int, any) {
			return http.StatusServiceUnavailable, map[string]string{"error": "down"}
		},
		"all rate limited": func(relayRequest) (int, any) {
			return http.StatusOK, relayResponse{Results: []relayResult{{Error: "rate_limited"}, {Error: "provider_error"}}}
		},
		"short result list": func(relayRequest) (int, any) { return http.StatusOK, relayResponse{Results: []relayResult{{OK: true}}} },
	} {
		f.reply = reply
		err := f.ch.Send(f.ctx, f.config(), firedMsg)
		if err == nil || errors.Is(err, errPermanent) {
			t.Errorf("%s: err = %v; want a retryable error", name, err)
		}
	}
	f.reply = func(relayRequest) (int, any) {
		return http.StatusOK, relayResponse{Results: []relayResult{{OK: true}, {Error: "provider_error"}}}
	}
	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Errorf("one delivered: err = %v; want nil", err)
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	raw, _ := json.Marshal(map[string]any{"relay": gone.URL})
	if err := f.ch.Send(f.ctx, raw, firedMsg); err == nil || errors.Is(err, errPermanent) {
		t.Errorf("unreachable relay: err = %v; want a retryable error", err)
	}
}

func TestAppSendsBatchesOfOneHundred(t *testing.T) {
	f := newAppFixture(t)
	for u := 0; u < 6; u++ {
		uid := f.user(fmt.Sprintf("u%d", u), "viewer", "")
		for p := 0; p < 17; p++ {
			f.phone(uid, "fcm", fmt.Sprintf("t-%d-%d", u, p), "", "info", "full")
		}
	}
	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Fatal(err)
	}
	if batches, _ := f.take(); fmt.Sprint(batches) != "[100 2]" {
		t.Fatalf("batches = %v; want [100 2]", batches)
	}
}

func TestAppUsesTheBuiltInRelay(t *testing.T) {
	f := newAppFixture(t)
	f.phone(f.user("u", "viewer", ""), "fcm", "tok", "", "info", "full")
	ch := NewAppChannel(f.st, f.relay.URL)
	if err := ch.Send(f.ctx, json.RawMessage(`{"user_ids":[]}`), firedMsg); err != nil {
		t.Fatal(err)
	}
	if _, msgs := f.take(); len(msgs) != 1 {
		t.Fatalf("built-in relay received %d messages", len(msgs))
	}
}

// B8: the relay address is shown unmasked in API responses, so it may carry
// no credentials, query or fragment.
func TestAppRelayAddressRules(t *testing.T) {
	f := newAppFixture(t)
	for _, relay := range []string{
		"https://user:pw@relay.example.com", "https://user@relay.example.com",
		"https://relay.example.com/?key=1", "https://relay.example.com?",
		"https://relay.example.com/#frag", "https://relay.example.com#",
		"relay.example.com", "https:///v1", "ftp://relay.example.com", "https://relay.example.com:x",
	} {
		raw, _ := json.Marshal(map[string]any{"relay": relay})
		if err := f.ch.Validate(raw); err == nil {
			t.Errorf("relay %q accepted", relay)
		}
	}
	for _, relay := range []string{"http://relay.lan:8080", "https://relay.example.com/base/", " https://relay.example.com "} {
		raw, _ := json.Marshal(map[string]any{"relay": relay})
		if err := f.ch.Validate(raw); err != nil {
			t.Errorf("relay %q: %v", relay, err)
		}
	}
	if err := NewAppChannel(f.st, "https://u:p@relay.example.com").Validate(json.RawMessage(`{}`)); err == nil {
		t.Error("a built-in relay with credentials was accepted")
	}
	if err := f.ch.Validate(json.RawMessage(`{}`)); !errors.Is(err, ErrNoPushRelay) {
		t.Errorf("no relay: err = %v; want ErrNoPushRelay", err)
	}

	// A path is kept: the request goes to <relay>/v1/push.
	f.phone(f.user("u", "viewer", ""), "fcm", "tok", "", "info", "full")
	prefixed := httptest.NewServer(http.StripPrefix("/base", f.relay.Config.Handler))
	defer prefixed.Close()
	raw, _ := json.Marshal(map[string]any{"relay": prefixed.URL + "/base/"})
	if err := f.ch.Send(f.ctx, raw, firedMsg); err != nil {
		t.Fatal(err)
	}
	if _, msgs := f.take(); len(msgs) != 1 {
		t.Fatalf("relay under a path received %d messages", len(msgs))
	}

	for raw, want := range map[string]string{
		`{"relay":" https://r.example.com/ "}`: " https://r.example.com/ ",
		`{"user_ids":[3]}`:                     "",
		`not json`:                             "",
	} {
		if got := AppRelay(json.RawMessage(raw)); got != want {
			t.Errorf("AppRelay(%s) = %q; want %q", raw, got, want)
		}
	}
}

// The relay refuses a title over 256 bytes and a body over 1024 bytes, so
// both are cut by bytes as well as by characters, and stay valid UTF-8.
func TestAppPushFitsTheRelayLimits(t *testing.T) {
	f := newAppFixture(t)
	f.phone(f.user("u", "viewer", ""), "fcm", "tok", "", "info", "full")
	m := firedMsg
	m.Title = strings.Repeat("盘", 200)
	m.Body = strings.Repeat("\U0001D11E", 400) + "\n\t  tail"
	if err := f.ch.Send(f.ctx, f.config(), m); err != nil {
		t.Fatal(err)
	}
	_, msgs := f.take()
	if len(msgs) != 1 {
		t.Fatalf("sent %d messages", len(msgs))
	}
	title, body := msgs[0].Title, msgs[0].Body
	if len(title) > 256 || utf8.RuneCountInString(title) > 120 || !utf8.ValidString(title) ||
		!strings.HasPrefix(title, "[CRITICAL] 盘") || !strings.HasSuffix(title, "…") {
		t.Fatalf("title has %d bytes, %d runes: %q", len(title), utf8.RuneCountInString(title), title)
	}
	if len(body) > 1024 || utf8.RuneCountInString(body) != 180 || !utf8.ValidString(body) || !strings.HasSuffix(body, "…") {
		t.Fatalf("body has %d bytes, %d runes", len(body), utf8.RuneCountInString(body))
	}

	m = firedMsg
	m.Title, m.Body = "bad\xffbyte", "line one\n\n  line\ttwo"
	if err := f.ch.Send(f.ctx, f.config(), m); err != nil {
		t.Fatal(err)
	}
	if _, msgs = f.take(); !utf8.ValidString(msgs[0].Title) || msgs[0].Body != "line one line two" {
		t.Fatalf("title %q, body %q", msgs[0].Title, msgs[0].Body)
	}
}

// invalid_token clears the push registration only: the phone stays paired
// and keeps its push preferences.
func TestAppInvalidTokenKeepsThePhone(t *testing.T) {
	f := newAppFixture(t)
	u := f.user("u", "viewer", "")
	id := f.phone(u, "fcm", "gone", "", "warning", "generic")
	f.reply = func(req relayRequest) (int, any) {
		return http.StatusOK, relayResponse{Results: []relayResult{{Error: "invalid_token"}}}
	}
	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Fatal(err)
	}
	devs, err := f.st.ListMobileDevices(f.ctx, u)
	if err != nil || len(devs) != 1 || devs[0].ID != id || devs[0].PushToken != "" || devs[0].PushProvider != "" ||
		devs[0].PushMinSeverity != "warning" || devs[0].PushPrivacy != "generic" {
		t.Fatalf("phones = %+v, %v", devs, err)
	}
}

// Failed phones of a batch that reached someone are not retried: the
// dispatcher would resend to every phone, including the delivered ones.
func TestAppPartialFailureIsNotRetried(t *testing.T) {
	f := newAppFixture(t)
	u := f.user("u", "viewer", "")
	f.phone(u, "fcm", "one", "", "info", "full")
	f.phone(u, "fcm", "two", "", "info", "full")
	f.phone(u, "fcm", "three", "", "info", "full")
	f.reply = func(relayRequest) (int, any) {
		return http.StatusOK, relayResponse{Results: []relayResult{{Error: "rate_limited"}, {OK: true}, {Error: "provider_error"}}}
	}
	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Fatalf("err = %v; want nil", err)
	}
	if left, _ := f.st.ListPushTargets(f.ctx, nil); len(left) != 3 {
		t.Fatalf("rate_limited or provider_error dropped a token: %+v", left)
	}
}

// The log line has counts only: no token, title, body or device.
func TestAppLogsCountsOnly(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	f := newAppFixture(t)
	u := f.user("u", "viewer", "")
	f.phone(u, "fcm", "secret-token-1", "", "info", "full")
	f.phone(u, "fcm", "secret-token-2", "", "info", "full")
	f.reply = func(relayRequest) (int, any) {
		return http.StatusOK, relayResponse{Results: []relayResult{{OK: true}, {Error: "invalid_token"}}}
	}
	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "notify: app push") || !strings.Contains(out, "delivered=1") || !strings.Contains(out, "invalid_tokens=1") {
		t.Fatalf("log = %q", out)
	}
	for _, leak := range []string{"secret-token", "Disk", "磁", "nas", f.relay.URL} {
		if strings.Contains(out, leak) {
			t.Fatalf("log contains %q: %s", leak, out)
		}
	}
}

// A request never exceeds the relay's 256 KiB body cap, even with 100
// phones whose FCM tokens have the longest length the hub accepts.
func TestAppBatchesStayUnderTheRelayBodyLimit(t *testing.T) {
	f := newAppFixture(t)
	n := 0
	for u := 0; u < 6; u++ {
		uid := f.user(fmt.Sprintf("u%d", u), "viewer", "")
		for p := 0; p < 17; p++ {
			f.phone(uid, "fcm", fmt.Sprintf("%04d", n)+strings.Repeat("x", 4092), "", "info", "full")
			n++
		}
	}
	var mu sync.Mutex
	var sizes []int64
	sized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sizes = append(sizes, r.ContentLength)
		mu.Unlock()
		if r.ContentLength > 256<<10 {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		f.relay.Config.Handler.ServeHTTP(w, r)
	}))
	defer sized.Close()
	raw, _ := json.Marshal(map[string]any{"relay": sized.URL})
	if err := f.ch.Send(f.ctx, raw, firedMsg); err != nil {
		t.Fatal(err)
	}
	batches, msgs := f.take()
	if len(msgs) != n {
		t.Fatalf("relay received %d of %d messages in batches %v (sizes %v)", len(msgs), n, batches, sizes)
	}
	for i, s := range sizes {
		if s <= 0 || s > 256<<10 || batches[i] > 100 {
			t.Fatalf("request %d: %d bytes, %d messages", i, s, batches[i])
		}
	}
}

// An app channel that reaches no phone must not report success: a test
// send says why, and a real alert falls back to the other channels. Phones
// that the users' own filters skip are a choice, not a failure.
func TestAppWithoutRegisteredPhonesFails(t *testing.T) {
	f := newAppFixture(t)
	noPhones := func(name string, cfg json.RawMessage, m Message) {
		t.Helper()
		err := f.ch.Send(f.ctx, cfg, m)
		if !errors.Is(err, errPermanent) || !strings.Contains(err.Error(), "no paired phone has push notifications turned on") {
			t.Errorf("%s: err = %v; want the permanent no-phone error", name, err)
		}
		if batches, _ := f.take(); len(batches) != 0 {
			t.Errorf("%s: requests %v", name, batches)
		}
	}
	test := Message{Event: EventTest, Severity: "info", Title: "Test notification"}
	noPhones("no phone at all", f.config(), test)
	alice := f.user("alice", "viewer", "")
	if _, err := f.st.CreateMobileDevice(f.ctx, alice, "phone", "android", "", "h-off", "w-off", 1); err != nil {
		t.Fatal(err)
	}
	noPhones("a phone without push", f.config(), firedMsg)
	bob := f.user("bob", "viewer", "")
	f.phone(bob, "fcm", "bob-tok", "", "critical", "full")
	noPhones("only another user has push", f.config(alice), test)

	// Bob's phone exists but wants critical only: nothing to send, no error.
	if err := f.ch.Send(f.ctx, f.config(bob), Message{Event: EventFired, Severity: "warning", Title: "t"}); err != nil {
		t.Fatalf("filtered by severity: err = %v; want nil", err)
	}
	// A security event reaches administrators only: bob is a viewer.
	if err := f.ch.Send(f.ctx, f.config(), Message{Event: EventSecurity, Severity: "critical", Title: "Login locked"}); err != nil {
		t.Fatalf("security event to a viewer's phone: err = %v; want nil", err)
	}
	if batches, _ := f.take(); len(batches) != 0 {
		t.Fatalf("requests without targets: %v", batches)
	}
}

// The relay refuses a malformed or oversized request whatever the retry:
// 400 and 413 are permanent.
func TestAppRelayRefusalsArePermanent(t *testing.T) {
	f := newAppFixture(t)
	f.phone(f.user("u", "viewer", ""), "fcm", "tok", "", "info", "full")
	for _, status := range []int{http.StatusBadRequest, http.StatusRequestEntityTooLarge} {
		f.reply = func(relayRequest) (int, any) { return status, map[string]string{"error": "bad_request"} }
		if err := f.ch.Send(f.ctx, f.config(), firedMsg); !errors.Is(err, errPermanent) {
			t.Errorf("http %d: err = %v; want errPermanent", status, err)
		}
	}
	for _, status := range []int{http.StatusTooManyRequests, http.StatusBadGateway} {
		f.reply = func(relayRequest) (int, any) { return status, map[string]string{"error": "x"} }
		if err := f.ch.Send(f.ctx, f.config(), firedMsg); err == nil || errors.Is(err, errPermanent) {
			t.Errorf("http %d: err = %v; want a retryable error", status, err)
		}
	}
}

// The generic text follows the account's language. An account that follows
// the browser (locale "") gets English: the web panel's own default when
// the browser asks for neither language, and the hub cannot see the browser.
func TestAppGenericTextLanguage(t *testing.T) {
	f := newAppFixture(t)
	for _, c := range []struct{ name, locale, token string }{
		{"follows", "", "t-default"}, {"english", "en", "t-en"}, {"chinese", "zh-CN", "t-zh"}, {"traditional", "zh-TW", "t-tw"},
	} {
		f.phone(f.user(c.name, "viewer", c.locale), "fcm", c.token, "", "info", "generic")
	}
	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Fatal(err)
	}
	_, msgs := f.take()
	got := map[string]string{}
	for _, m := range msgs {
		got[m.Token] = m.Body
	}
	want := map[string]string{"t-default": "You have a new alert", "t-en": "You have a new alert", "t-zh": "有新的告警", "t-tw": "有新的告警"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("generic bodies = %v; want %v", got, want)
	}
}

// Each request to the relay may take longer than the relay's own budget
// for it (relay.DefaultSendTimeout): the hub must not give up while the
// relay is still delivering, or a retry would push to the reached phones
// again. The channel's whole budget covers more than one such request.
func TestAppWaitsLongerThanTheRelay(t *testing.T) {
	if appPostTimeout <= relay.DefaultSendTimeout {
		t.Fatalf("appPostTimeout %v must exceed the relay's %v", appPostTimeout, relay.DefaultSendTimeout)
	}
	ch := NewAppChannel(nil, "")
	if ch.SendTimeout() < 2*appPostTimeout {
		t.Fatalf("SendTimeout %v leaves room for fewer than two requests of %v", ch.SendTimeout(), appPostTimeout)
	}
	d := NewDispatcher(nil, nil, clock.Real())
	defer d.Close()
	if ch.SendTimeout() <= d.sendTimeout {
		t.Fatalf("SendTimeout %v is not longer than the dispatcher's %v", ch.SendTimeout(), d.sendTimeout)
	}
}

// A batch that could not get appPostTimeout before the channel's deadline
// is not sent: the hub would give up on it while the relay delivers.
func TestAppSkipsBatchesItCannotWaitFor(t *testing.T) {
	f := newAppFixture(t)
	f.phone(f.user("u", "viewer", ""), "fcm", "tok", "", "info", "full")
	ctx, cancel := context.WithTimeout(f.ctx, appPostTimeout/2)
	defer cancel()
	err := f.ch.Send(ctx, f.config(), firedMsg)
	if err == nil || errors.Is(err, errPermanent) {
		t.Fatalf("err = %v; want a retryable error", err)
	}
	if batches, _ := f.take(); len(batches) != 0 {
		t.Fatalf("sent %v with too little time left", batches)
	}
}

// push_available is per user: true only when an enabled app channel with a
// usable relay would push to that user.
func TestPushAvailableIsPerUser(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	box, err := secret.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	add := func(name, cfg string, enabled bool) int64 {
		t.Helper()
		enc, err := box.Seal(json.RawMessage(cfg))
		if err != nil {
			t.Fatal(err)
		}
		id, err := st.CreateChannel(ctx, &store.Channel{Name: name, Type: AppType, ConfigEnc: enc, Enabled: enabled, MinSeverity: "info", CreatedAt: 1})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	check := func(d *Dispatcher, uid int64, want bool) {
		t.Helper()
		if got, err := d.PushAvailable(ctx, uid); err != nil || got != want {
			t.Fatalf("PushAvailable(%d) = %v, %v; want %v", uid, got, err, want)
		}
	}

	without := NewDispatcher(st, box, clk) // no app channel type at all
	defer without.Close()
	d := NewDispatcher(st, box, clk)
	defer d.Close()
	d.Use(NewAppChannel(st, ""))

	check(d, 1, false) // no channel
	add("off", `{"user_ids":[],"relay":"https://r.example.com"}`, false)
	check(d, 1, false) // disabled
	add("no relay", `{"user_ids":[]}`, true)
	check(d, 1, false) // no relay and none built in
	add("two", `{"user_ids":[2],"relay":"https://r.example.com"}`, true)
	check(d, 1, false)
	check(d, 2, true)
	check(without, 2, false)
	add("all", `{"user_ids":[],"relay":"https://r.example.com"}`, true)
	check(d, 1, true)

	// The built-in relay makes the channel without one usable.
	builtIn := NewDispatcher(st, box, clk)
	defer builtIn.Close()
	builtIn.Use(NewAppChannel(st, "https://built-in.example.com"))
	check(builtIn, 3, true)
}

// A deleted user's id leaves every app channel, so that a new user who gets
// the same SQLite id does not inherit the pushes. A list that empties would
// mean "every user", so the caller disables that channel instead.
func TestAppConfigWithoutUser(t *testing.T) {
	for _, c := range []struct {
		in, out        string
		changed, empty bool
	}{
		{`{"user_ids":[1,2,3],"relay":" https://r.example.com/ "}`, `{"user_ids":[1,3],"relay":" https://r.example.com/ "}`, true, false},
		{`{"user_ids":[1,3],"relay":"https://r.example.com"}`, ``, false, false},
		{`{"user_ids":[],"relay":"https://r.example.com"}`, ``, false, false},
		{`{"user_ids":[2]}`, `{"user_ids":[],"relay":""}`, true, true},
	} {
		out, changed, empty, err := AppConfigWithoutUser(json.RawMessage(c.in), 2)
		if err != nil || changed != c.changed || empty != c.empty || (changed && string(out) != c.out) {
			t.Errorf("%s: %s, changed %v, empty %v, err %v", c.in, out, changed, empty, err)
		}
	}
	if _, _, _, err := AppConfigWithoutUser(json.RawMessage(`not json`), 2); err == nil {
		t.Error("a broken config was accepted")
	}
}
