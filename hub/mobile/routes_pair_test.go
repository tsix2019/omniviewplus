package mobile

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

var (
	digits8 = regexp.MustCompile(`^[0-9]{8}$`)
	keyRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
)

// completeBody is a manual entry: the code without the QR key.
func completeBody(code string) map[string]string {
	return map[string]string{"code": code, "name": "Pixel 9", "platform": "android", "app_version": "0.6.0"}
}

// scanBody is a scanned QR code: the code and its key.
func scanBody(code, key string) map[string]string {
	b := completeBody(code)
	b["key"] = key
	return b
}

// otherCode returns an 8-digit code that differs from every code given.
func otherCode(codes ...string) string {
	for _, c := range []string{"00000000", "11111111", "22222222"} {
		used := false
		for _, x := range codes {
			used = used || c == x
		}
		if !used {
			return c
		}
	}
	panic("unreachable")
}

func TestPairStartNeedsACookieSession(t *testing.T) {
	e := newTestEnv(t)
	if r := e.Do(auth.RoleViewer, "POST", "/api/v1/mobile/pair/start", map[string]any{}); r.Status != 403 || r.ErrorCode() != "session_required" {
		t.Fatalf("API token: %d %q; want 403 session_required", r.Status, r.ErrorCode())
	}
	if r := e.Do(hubtest.Anonymous, "POST", "/api/v1/mobile/pair/start", map[string]any{}); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("anonymous: %d %q; want 401 unauthorized", r.Status, r.ErrorCode())
	}
	phone := e.pair("viewer", "p", "ios")
	if r := e.bearer(phone.Token, "POST", "/api/v1/mobile/pair/start", map[string]any{}); r.Status != 403 || r.ErrorCode() != "session_required" {
		t.Fatalf("phone token: %d %q; want 403 session_required", r.Status, r.ErrorCode())
	}
}

func TestPairStartReturnsCodeAndQR(t *testing.T) {
	e := newTestEnv(t)
	r := e.withCookie(e.login("viewer"), "POST", "/api/v1/mobile/pair/start", map[string]any{}).mustStatus(http.StatusOK)
	var out pairStart
	r.JSON(&out)
	if !digits8.MatchString(out.Code) || out.ExpiresAt != hubtest.StartMS+5*60*1000 {
		t.Fatalf("pair start = %+v", out)
	}
	key := out.key(t)
	if !keyRe.MatchString(key) {
		t.Fatalf("QR key %q does not match %s", key, keyRe)
	}
	if out.HubURL != "http://hub.test" || out.QR != "ovp://pair?u=http%3A%2F%2Fhub.test&c="+out.Code+"&k="+key {
		t.Fatalf("hub_url %q, qr %q", out.HubURL, out.QR)
	}
	// The key is only in the QR text: no other field, no audit entry.
	if n := strings.Count(string(r.Body), key); n != 1 {
		t.Fatalf("the key appears %d times in the response %s; want once (in qr)", n, r.Body)
	}
	if r.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", r.Header.Get("Cache-Control"))
	}
	a := e.auditHas("mobile.pair_start", out.Code, key)
	if a == nil || a.Username != "viewer" || a.Target != "user:"+itoa(e.UserID(auth.RoleViewer)) {
		t.Fatalf("audit entry = %+v", a)
	}

	pub := newTestEnv(t, withConfig(func(c *config.Config) { c.PublicURL = "https://mon.example.com/" }))
	got := pub.startPairing("admin")
	if got.HubURL != "https://mon.example.com" || got.QR != "ovp://pair?u=https%3A%2F%2Fmon.example.com&c="+got.Code+"&k="+got.key(t) {
		t.Fatalf("with public_url: %+v", got)
	}
	if !keyRe.MatchString(got.key(t)) || got.key(t) == key {
		t.Fatalf("second key %q (first %q)", got.key(t), key)
	}
}

func TestPairCompleteIssuesWorkingTokens(t *testing.T) {
	e := newTestEnv(t, withConfig(func(c *config.Config) { c.PublicURL = "https://mon.example.com" }))
	start := e.startPairing("operator")
	key := start.key(t)
	r := e.anon("POST", "/api/v1/mobile/pair/complete", map[string]string{
		"code": strings.Replace(start.Code, start.Code[:4], start.Code[:4]+" ", 1), "key": key,
		"name": "  iPhone\u202e 17\x07 ", "platform": "ios", "app_version": "0.6.0",
	}).mustStatus(http.StatusOK)
	if r.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", r.Header.Get("Cache-Control"))
	}
	var s session
	r.JSON(&s)
	if !strings.HasPrefix(s.Token, auth.MobileTokenPrefix) || !strings.HasPrefix(s.WidgetToken, auth.WidgetTokenPrefix) {
		t.Fatalf("tokens %q %q", s.Token, s.WidgetToken)
	}
	if s.User.ID != e.UserID(auth.RoleOperator) || s.User.Username != "operator" || s.User.Role != "operator" {
		t.Fatalf("user = %+v", s.User)
	}
	instance, err := e.Store.HubInstanceID(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.Hub.ID != instance || len(instance) != 32 || s.Hub.Name != "mon.example.com" || s.Hub.Version != meta.Version || s.Hub.PushAvailable {
		t.Fatalf("hub = %+v (instance %q)", s.Hub, instance)
	}

	var me struct {
		User struct {
			Username string `json:"username"`
		} `json:"user"`
		ViaToken bool `json:"via_token"`
	}
	e.bearer(s.Token, "GET", "/api/v1/me", nil).mustStatus(http.StatusOK).JSON(&me)
	if me.User.Username != "operator" || !me.ViaToken {
		t.Fatalf("/me with the phone token = %+v", me)
	}

	devs, err := e.Store.ListMobileDevices(context.Background(), s.User.ID)
	if err != nil || len(devs) != 1 || devs[0].ID != s.DeviceID || devs[0].Name != "iPhone 17" || devs[0].Platform != "ios" || devs[0].AppVersion != "0.6.0" {
		t.Fatalf("stored phones = %+v, %v", devs, err)
	}
	a := e.auditHas("mobile.pair", start.Code, key, s.Token, s.WidgetToken)
	if a == nil || a.Username != "operator" || a.Target != "mobile_device:"+itoa(s.DeviceID) ||
		a.Detail != `{"name":"iPhone 17","platform":"ios"}` {
		t.Fatalf("audit entry = %+v", a)
	}
}

func TestPairCompleteByHand(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	var s session
	e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code[:4]+"-"+start.Code[4:])).mustStatus(http.StatusOK).JSON(&s)
	if s.User.Username != "viewer" || !strings.HasPrefix(s.Token, auth.MobileTokenPrefix) {
		t.Fatalf("session = %+v", s)
	}
	// The QR key died with its code.
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(start.Code, start.key(t))); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("scan after manual use: %d %q", r.Status, r.ErrorCode())
	}
}

func TestPairCodeIsOneTimeAndExpires(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code)).mustStatus(http.StatusOK)
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code)); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("second use: %d %q", r.Status, r.ErrorCode())
	}
	if a := e.auditHas("mobile.pair_fail", start.Code, start.key(t)); a == nil || a.Username != "" {
		t.Fatalf("the failed attempt was not audited as anonymous: %+v", a)
	}

	late := e.startPairing("viewer")
	e.Clock.Advance(5 * time.Minute)
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(late.Code)); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("expired code: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(late.Code, late.key(t))); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("expired code, scanned: %d %q", r.Status, r.ErrorCode())
	}
}

// Five wrong manual entries void manual entry of every open code. The QR
// path is not affected (TestPairByQRWorksAfterFiveWrongManualCodes).
func TestPairCodeManualEntryVoidedAfterFiveWrongCodes(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	wrong := otherCode(start.Code)
	for i := 0; i < 5; i++ {
		if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(wrong)); r.ErrorCode() != "invalid_pair_code" {
			t.Fatalf("wrong code %d: %d %q", i+1, r.Status, r.ErrorCode())
		}
	}
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code)); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("manual entry after five failures: %d %q", r.Status, r.ErrorCode())
	}
}

// P4-e: an anonymous client typing wrong codes cannot stop a scan.
func TestPairByQRWorksAfterFiveWrongManualCodes(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	wrong := otherCode(start.Code)
	for i := 0; i < 5; i++ {
		e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(wrong))
	}
	var s session
	e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(start.Code, start.key(t))).mustStatus(http.StatusOK).JSON(&s)
	if s.User.Username != "viewer" {
		t.Fatalf("session = %+v", s)
	}
}

// A wrong key is refused like a wrong code, never falls back to manual
// entry, and neither consumes the code nor counts toward voiding it.
func TestPairWrongKeyNeitherConsumesNorVoidsTheCode(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	key := start.key(t)
	wrongKeys := []string{
		strings.Repeat("A", 22),
		key[:21] + oneOff(key[21]),
		"short",
		key + "x",
		strings.ToUpper(key) + "!",
		" " + key,
	}
	for _, k := range wrongKeys {
		if k == key {
			continue
		}
		r := e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(start.Code, k))
		if r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
			t.Fatalf("key %q: %d %q; want 401 invalid_pair_code", k, r.Status, r.ErrorCode())
		}
	}
	if a := e.auditHas("mobile.pair_fail", start.Code, key); a == nil {
		t.Fatal("a wrong key was not audited")
	}
	// Six misses: more than pairMaxFailures, yet manual entry still works.
	var s session
	e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code)).mustStatus(http.StatusOK).JSON(&s)
	if s.User.Username != "viewer" {
		t.Fatalf("session = %+v", s)
	}
}

// oneOff returns a key character other than c.
func oneOff(c byte) string {
	if c == 'A' {
		return "B"
	}
	return "A"
}

func TestPairKeyAndCodeAreSingleUse(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(start.Code, start.key(t))).mustStatus(http.StatusOK)
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(start.Code, start.key(t))); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("second scan: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code)); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("manual entry after the scan: %d %q", r.Status, r.ErrorCode())
	}
}

func TestPairKeyBelongsToItsCode(t *testing.T) {
	e := newTestEnv(t)
	a := e.startPairing("viewer")
	b := e.startPairing("operator")
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(b.Code, a.key(t))); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("key of A with code B: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(a.Code, b.key(t))); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("key of B with code A: %d %q", r.Status, r.ErrorCode())
	}
	var sa, sb session
	e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(a.Code, a.key(t))).mustStatus(http.StatusOK).JSON(&sa)
	e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(b.Code, b.key(t))).mustStatus(http.StatusOK).JSON(&sb)
	if sa.User.Username != "viewer" || sb.User.Username != "operator" {
		t.Fatalf("paired %q and %q", sa.User.Username, sb.User.Username)
	}
}

// The per-address limit counts manual entries and scans alike.
func TestPairCompleteIsRateLimitedPerAddress(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	for i := 0; i < 10; i++ {
		body := completeBody("12345678")
		if i%2 == 1 {
			body = scanBody("12345678", strings.Repeat("A", 22))
		}
		if r := e.anon("POST", "/api/v1/mobile/pair/complete", body); r.Status != 401 {
			t.Fatalf("attempt %d: %d %q", i+1, r.Status, r.ErrorCode())
		}
	}
	for _, body := range []map[string]string{completeBody("12345678"), scanBody(start.Code, start.key(t))} {
		r := e.anon("POST", "/api/v1/mobile/pair/complete", body)
		if r.Status != 429 || r.ErrorCode() != "rate_limited" || r.Header.Get("Retry-After") != "60" {
			t.Fatalf("11th attempt %v: %d %q Retry-After %q", body, r.Status, r.ErrorCode(), r.Header.Get("Retry-After"))
		}
	}
	e.Clock.Advance(time.Minute)
	// The refused scan did not use the code.
	e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(start.Code, start.key(t))).mustStatus(http.StatusOK)
}

func TestPairCompleteValidatesBeforeUsingTheCode(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	for _, body := range []any{
		map[string]string{"code": start.Code, "name": "p", "platform": "windows"},
		map[string]string{"code": start.Code, "name": "   ", "platform": "ios"},
		map[string]string{"code": start.Code, "name": "\u202e\x07", "platform": "ios"},
		map[string]string{"code": start.Code, "name": strings.Repeat("n", 65), "platform": "ios"},
		map[string]string{"code": start.Code, "name": "p", "platform": "ios", "app_version": strings.Repeat("1", 33)},
		map[string]string{"code": start.Code, "name": "p", "platform": "ios", "colour": "red"},
		"not json",
	} {
		if r := e.anon("POST", "/api/v1/mobile/pair/complete", body); r.Status != 400 || r.ErrorCode() != "bad_request" {
			t.Fatalf("body %v: %d %q; want 400 bad_request", body, r.Status, r.ErrorCode())
		}
	}
	if e.auditHas("mobile.pair_fail") != nil {
		t.Fatal("a refused request was counted as a pairing failure")
	}
	// Limits count characters after cleaning: 64 runes of CJK are fine.
	body := scanBody(start.Code, start.key(t))
	body["name"] = " " + strings.Repeat("机", 64) + "\u2066 "
	body["app_version"] = strings.Repeat("1", 32)
	var s session
	e.anon("POST", "/api/v1/mobile/pair/complete", body).mustStatus(http.StatusOK).JSON(&s)
	devs, err := e.Store.ListMobileDevices(context.Background(), s.User.ID)
	if err != nil || len(devs) != 1 || devs[0].Name != strings.Repeat("机", 64) {
		t.Fatalf("stored phones = %+v, %v", devs, err)
	}
}

func TestPairCompleteRefusesDisabledUsers(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	disabled := true
	if err := e.Store.UpdateUserAdmin(context.Background(), e.UserID(auth.RoleViewer), nil, &disabled); err != nil {
		t.Fatal(err)
	}
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(start.Code, start.key(t))); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("disabled user: %d %q", r.Status, r.ErrorCode())
	}
	if a := e.auditHas("mobile.pair_fail"); a == nil || a.Target != "user:"+itoa(e.UserID(auth.RoleViewer)) || a.Detail != `{"reason":"user"}` {
		t.Fatalf("audit entry = %+v", a)
	}
}

func TestPairCompleteNeedsAPasswordChange(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	u, err := e.Store.UserByID(context.Background(), e.UserID(auth.RoleViewer))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Store.SetUserPassword(context.Background(), u.ID, u.PasswordHash, true); err != nil {
		t.Fatal(err)
	}
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(start.Code, start.key(t))); r.Status != 403 || r.ErrorCode() != "password_change_required" {
		t.Fatalf("must change password: %d %q", r.Status, r.ErrorCode())
	}
	if devs, err := e.Store.ListMobileDevices(context.Background(), u.ID); err != nil || len(devs) != 0 {
		t.Fatalf("phones = %+v, %v; want none", devs, err)
	}
	// The refusal did not use up the code: after the password change the
	// same code works, by hand as well.
	if err := e.Store.SetUserPassword(context.Background(), u.ID, u.PasswordHash, false); err != nil {
		t.Fatal(err)
	}
	e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code)).mustStatus(http.StatusOK)
}

func loginBody(username, password string) map[string]string {
	return map[string]string{"username": username, "password": password, "name": "Pixel 9", "platform": "android", "app_version": "0.6.0"}
}

func TestMobileLoginIssuesTokensWithoutASession(t *testing.T) {
	e := newTestEnv(t)
	r := e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", hubtest.Password)).mustStatus(http.StatusOK)
	if r.Header.Get("Set-Cookie") != "" {
		t.Fatalf("phone login set a cookie: %q", r.Header.Get("Set-Cookie"))
	}
	if r.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", r.Header.Get("Cache-Control"))
	}
	var s session
	r.JSON(&s)
	if !strings.HasPrefix(s.Token, auth.MobileTokenPrefix) || s.User.Username != "viewer" || s.Hub.Name == "" {
		t.Fatalf("session = %+v", s)
	}
	var n int
	if err := e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM sessions WHERE user_id = ?`, s.User.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d cookie sessions after a phone login (%v); want 0", n, err)
	}
	a := e.auditHas("mobile.login", s.Token, s.WidgetToken, hubtest.Password)
	if a == nil || a.Username != "viewer" || a.Target != "mobile_device:"+itoa(s.DeviceID) {
		t.Fatalf("audit entry = %+v", a)
	}
	if e.auditHas("login.success") != nil {
		t.Fatal("a phone login was audited as a web sign-in")
	}

	if r := e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", "wrong password")); r.Status != 401 || r.ErrorCode() != "invalid_credentials" {
		t.Fatalf("wrong password: %d %q", r.Status, r.ErrorCode())
	}
	if a := e.auditHas("login.fail", "wrong password"); a == nil || a.Target != "user:viewer" {
		t.Fatalf("the failed phone login was not audited: %+v", a)
	}
}

func TestMobileLoginValidatesBeforeCountingFailures(t *testing.T) {
	e := newTestEnv(t)
	bad := loginBody("viewer", "wrong password")
	bad["platform"] = "symbian"
	for i := 0; i < auth.LoginMaxFailures+1; i++ {
		if r := e.anon("POST", "/api/v1/mobile/login", bad); r.Status != 400 || r.ErrorCode() != "bad_request" {
			t.Fatalf("attempt %d: %d %q", i+1, r.Status, r.ErrorCode())
		}
	}
	e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", hubtest.Password)).mustStatus(http.StatusOK)
}

func TestMobileLoginSharesTheWebLockout(t *testing.T) {
	e := newTestEnv(t)
	var security []string
	e.Server.OnSecurity(func(title, body string) { security = append(security, title) })
	for i := 1; i < auth.LoginMaxFailures; i++ {
		if r := e.anon("POST", "/api/v1/mobile/login", loginBody("operator", "wrong password")); r.ErrorCode() != "invalid_credentials" {
			t.Fatalf("failure %d: %d %q", i, r.Status, r.ErrorCode())
		}
	}
	r := e.anon("POST", "/api/v1/mobile/login", loginBody("operator", "wrong password"))
	if r.Status != 429 || r.ErrorCode() != "locked" || r.Header.Get("Retry-After") != "900" {
		t.Fatalf("failure %d: %d %q Retry-After %q", auth.LoginMaxFailures, r.Status, r.ErrorCode(), r.Header.Get("Retry-After"))
	}
	if len(security) != 1 || e.auditHas("login.locked") == nil {
		t.Fatalf("security events %v; login.locked audited: %v", security, e.auditHas("login.locked") != nil)
	}
	web := e.anon("POST", "/api/v1/auth/login", map[string]string{"username": "operator", "password": hubtest.Password})
	if web.Status != 429 || web.ErrorCode() != "locked" {
		t.Fatalf("web login after the phone lockout: %d %q", web.Status, web.ErrorCode())
	}
	if r := e.anon("POST", "/api/v1/mobile/login", loginBody("operator", hubtest.Password)); r.Status != 429 || r.ErrorCode() != "locked" || len(security) != 1 {
		t.Fatalf("phone login while locked: %d %q, security events %v", r.Status, r.ErrorCode(), security)
	}
}

func TestMobileLoginHonoursAccountRules(t *testing.T) {
	ctx := context.Background()
	restrict := func(e *testEnv) {
		for k, v := range map[string]string{"oidc.enabled": "true", "oidc.disable_password_login": "true"} {
			if err := e.Store.SetSetting(ctx, k, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Without public_url OIDC is off (A6-2), so the stored restriction does
	// not apply, exactly as for the web login.
	noURL := newTestEnv(t)
	restrict(noURL)
	noURL.anon("POST", "/api/v1/mobile/login", loginBody("viewer", hubtest.Password)).mustStatus(http.StatusOK)

	e := newTestEnv(t, withConfig(func(c *config.Config) { c.PublicURL = "https://mon.example.com" }))
	restrict(e)
	if r := e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", hubtest.Password)); r.Status != 403 || r.ErrorCode() != "password_login_disabled" {
		t.Fatalf("non-admin under the OIDC restriction: %d %q", r.Status, r.ErrorCode())
	}
	if a := e.auditHas("login.fail"); a == nil || a.Username != "viewer" || a.Detail != `{"reason":"password_login_disabled"}` {
		t.Fatalf("refusal audit entry = %+v", a)
	}
	e.anon("POST", "/api/v1/mobile/login", loginBody("admin", hubtest.Password)).mustStatus(http.StatusOK)

	hash, err := auth.HashPasswordCost(hubtest.Password, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.CreateUser(ctx, "newbie", hash, "admin", true, hubtest.StartMS); err != nil {
		t.Fatal(err)
	}
	if r := e.anon("POST", "/api/v1/mobile/login", loginBody("newbie", hubtest.Password)); r.Status != 403 || r.ErrorCode() != "password_change_required" {
		t.Fatalf("must change password: %d %q", r.Status, r.ErrorCode())
	}
}

func TestTooManyPhones(t *testing.T) {
	e := newTestEnv(t)
	for i := 0; i < 20; i++ {
		e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", hubtest.Password)).mustStatus(http.StatusOK)
	}
	if r := e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", hubtest.Password)); r.Status != 409 || r.ErrorCode() != "too_many_devices" {
		t.Fatalf("21st phone: %d %q", r.Status, r.ErrorCode())
	}
	start := e.startPairing("viewer")
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(start.Code, start.key(t))); r.Status != 409 || r.ErrorCode() != "too_many_devices" {
		t.Fatalf("21st phone by QR: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code)); r.Status != 409 || r.ErrorCode() != "too_many_devices" {
		t.Fatalf("21st phone by hand: %d %q", r.Status, r.ErrorCode())
	}
	// The refusals did not use up the code: after one phone is revoked the
	// same code pairs the 20th.
	ctx := context.Background()
	devs, err := e.Store.ListMobileDevices(ctx, e.UserID(auth.RoleViewer))
	if err != nil || len(devs) != 20 {
		t.Fatalf("phones = %d, %v", len(devs), err)
	}
	if err := e.Store.DeleteMobileDevice(ctx, e.UserID(auth.RoleViewer), devs[0].ID); err != nil {
		t.Fatal(err)
	}
	e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(start.Code, start.key(t))).mustStatus(http.StatusOK)
}

// When the hub cannot describe itself, pairing and sign-in fail before the
// phone is created: no phone row is left that nobody holds the tokens of.
func TestIssueFailureLeavesNoPhone(t *testing.T) {
	broken := errors.New("store unavailable")
	e := newTestEnv(t, withPushAvailable(func(context.Context, int64) (bool, error) { return false, broken }))
	start := e.startPairing("viewer")
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", scanBody(start.Code, start.key(t))); r.Status != 500 {
		t.Fatalf("pairing: %d %s", r.Status, r.Body)
	}
	if r := e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", hubtest.Password)); r.Status != 500 {
		t.Fatalf("login: %d %s", r.Status, r.Body)
	}
	if devs, err := e.Store.ListMobileDevices(context.Background(), e.UserID(auth.RoleViewer)); err != nil || len(devs) != 0 {
		t.Fatalf("phones = %+v, %v; want none", devs, err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
