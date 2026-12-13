package mobile

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/ingest"
)

const apnsToken = "AB12CD34EF56AB12CD34EF56AB12CD34EF56AB12CD34EF56AB12CD34EF56AB12"

type pushStatus struct {
	Registered    bool `json:"registered"`
	PushAvailable bool `json:"push_available"`
}

func pushBody(provider, token, env, minSev, privacy string) map[string]string {
	return map[string]string{"provider": provider, "token": token, "env": env, "min_severity": minSev, "privacy": privacy}
}

func TestPushRegistration(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	phone := e.pair("viewer", "iPhone", "ios")

	var st pushStatus
	e.bearer(phone.Token, "PUT", "/api/v1/mobile/push", pushBody("apns", apnsToken, "sandbox", "critical", "generic")).
		mustStatus(http.StatusOK).JSON(&st)
	if !st.Registered || st.PushAvailable {
		t.Fatalf("status = %+v", st)
	}
	d, err := e.Store.MobileDeviceByTokenHash(ctx, ingest.HashToken(phone.Token))
	if err != nil || d.PushProvider != "apns" || d.PushToken != strings.ToLower(apnsToken) || d.PushEnv != "sandbox" ||
		d.PushMinSeverity != "critical" || d.PushPrivacy != "generic" {
		t.Fatalf("stored = %+v, %v", d, err)
	}
	a := e.auditHas("mobile.push", apnsToken, strings.ToLower(apnsToken))
	if a == nil || a.Username != "viewer" || a.Target != "mobile_device:"+itoa(phone.DeviceID) ||
		a.Detail != `{"min_severity":"critical","privacy":"generic","provider":"apns","registered":true}` {
		t.Fatalf("audit entry = %+v", a)
	}

	// FCM ignores env; an enabled app channel for every user makes push available.
	e.addAppChannel("phones", `{"user_ids":[],"relay":"https://relay.example.com"}`, true)
	fcm := "dQw4w9WgXcQ:APA91bH-example_token-123"
	e.bearer(phone.Token, "PUT", "/api/v1/mobile/push", pushBody("fcm", fcm, "sandbox", "info", "full")).
		mustStatus(http.StatusOK).JSON(&st)
	if !st.Registered || !st.PushAvailable {
		t.Fatalf("status = %+v", st)
	}
	d, _ = e.Store.MobileDeviceByTokenHash(ctx, ingest.HashToken(phone.Token))
	if d.PushProvider != "fcm" || d.PushToken != fcm || d.PushEnv != "" {
		t.Fatalf("stored = %+v", d)
	}
	e.auditHas("mobile.push", fcm)

	// An empty token unregisters and keeps the preferences.
	e.bearer(phone.Token, "PUT", "/api/v1/mobile/push", pushBody("", "", "", "warning", "full")).
		mustStatus(http.StatusOK).JSON(&st)
	d, _ = e.Store.MobileDeviceByTokenHash(ctx, ingest.HashToken(phone.Token))
	if st.Registered || d.PushToken != "" || d.PushProvider != "" || d.PushMinSeverity != "warning" {
		t.Fatalf("after unregister: %+v, %+v", st, d)
	}
	if a := e.auditHas("mobile.push", fcm); a == nil ||
		a.Detail != `{"min_severity":"warning","privacy":"full","provider":"","registered":false}` {
		t.Fatalf("unregister audit entry = %+v", a)
	}
}

func TestPushRegistrationValidation(t *testing.T) {
	e := newTestEnv(t)
	phone := e.pair("viewer", "p", "android")
	for name, body := range map[string]map[string]string{
		"apns not hex":     pushBody("apns", strings.Repeat("z", 64), "production", "warning", "full"),
		"apns too short":   pushBody("apns", "abcdef", "production", "warning", "full"),
		"apns too long":    pushBody("apns", strings.Repeat("a", 202), "production", "warning", "full"),
		"apns without env": pushBody("apns", apnsToken, "", "warning", "full"),
		"fcm with a space": pushBody("fcm", "abc def", "", "warning", "full"),
		"fcm non-ascii":    pushBody("fcm", "abcé", "", "warning", "full"),
		"fcm too long":     pushBody("fcm", strings.Repeat("a", 4097), "", "warning", "full"),
		"unknown provider": pushBody("pigeon", "abc", "", "warning", "full"),
		"no provider":      pushBody("", "abc", "", "warning", "full"),
		"bad severity":     pushBody("fcm", "abc", "", "loud", "full"),
		"bad privacy":      pushBody("fcm", "abc", "", "warning", "secret"),
		"missing severity": {"provider": "fcm", "token": "abc", "privacy": "full"},
	} {
		if r := e.bearer(phone.Token, "PUT", "/api/v1/mobile/push", body); r.Status != 400 || r.ErrorCode() != "bad_request" {
			t.Errorf("%s: %d %q; want 400 bad_request", name, r.Status, r.ErrorCode())
		}
	}
	// The longest APNs token and the longest FCM token are accepted.
	e.bearer(phone.Token, "PUT", "/api/v1/mobile/push", pushBody("apns", strings.Repeat("a", 200), "production", "warning", "full")).
		mustStatus(http.StatusOK)
	e.bearer(phone.Token, "PUT", "/api/v1/mobile/push", pushBody("fcm", strings.Repeat("a", 4096), "", "warning", "full")).
		mustStatus(http.StatusOK)
}

func TestPhoneOnlyRoutesWantThePhoneToken(t *testing.T) {
	e := newTestEnv(t)
	phone := e.pair("viewer", "p", "android")
	body := pushBody("fcm", "abc", "", "warning", "full")
	if r := e.Do(auth.RoleViewer, "PUT", "/api/v1/mobile/push", body); r.Status != 403 || r.ErrorCode() != "mobile_token_required" {
		t.Fatalf("API token on /mobile/push: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.Do(auth.RoleViewer, "DELETE", "/api/v1/mobile/self", nil); r.Status != 403 || r.ErrorCode() != "mobile_token_required" {
		t.Fatalf("API token on /mobile/self: %d %q", r.Status, r.ErrorCode())
	}
	cookie := e.login("viewer")
	if r := e.withCookie(cookie, "PUT", "/api/v1/mobile/push", body); r.Status != 403 || r.ErrorCode() != "mobile_token_required" {
		t.Fatalf("cookie on /mobile/push: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.withCookie(cookie, "DELETE", "/api/v1/mobile/self", nil); r.Status != 403 || r.ErrorCode() != "mobile_token_required" {
		t.Fatalf("cookie on /mobile/self: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.bearer(phone.WidgetToken, "PUT", "/api/v1/mobile/push", body); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("widget token on /mobile/push: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.bearer(phone.WidgetToken, "DELETE", "/api/v1/mobile/self", nil); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("widget token on /mobile/self: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.anon("DELETE", "/api/v1/mobile/self", nil); r.Status != 401 {
		t.Fatalf("no credentials on /mobile/self: %d %q", r.Status, r.ErrorCode())
	}
	// Nothing above removed or changed the phone.
	e.bearer(phone.Token, "GET", "/api/v1/me", nil).mustStatus(http.StatusOK)
}

func TestPhoneTokenHasTheUsersRole(t *testing.T) {
	e := newTestEnv(t)
	viewer := e.pair("viewer", "v", "android")
	operator := e.pair("operator", "o", "ios")
	newDevice := map[string]string{"name": "web-1"}
	if r := e.bearer(viewer.Token, "POST", "/api/v1/devices", newDevice); r.Status != 403 || r.ErrorCode() != "forbidden" {
		t.Fatalf("viewer phone creating a device: %d %q", r.Status, r.ErrorCode())
	}
	// No Origin header: phone tokens, like API tokens, skip the CSRF check.
	e.bearer(operator.Token, "POST", "/api/v1/devices", newDevice).mustStatus(http.StatusCreated)
	if r := e.bearer(operator.WidgetToken, "GET", "/api/v1/me", nil); r.Status != 401 {
		t.Fatalf("widget token on /me: %d %q", r.Status, r.ErrorCode())
	}
}

type deviceItem struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	PushEnabled bool   `json:"push_enabled"`
	Current     bool   `json:"current"`
}

type deviceList struct {
	Items      []deviceItem `json:"items"`
	NextCursor *string      `json:"next_cursor"`
}

// tokensWork reports whether the phone token opens /me and whether the
// widget token still authenticates (the summary route that serves widget
// tokens over HTTP arrives with Task 7).
func (e *testEnv) tokensWork(s session) (phone, widget bool) {
	e.t.Helper()
	r := e.bearer(s.Token, "GET", "/api/v1/me", nil)
	if r.Status != http.StatusOK && r.Status != http.StatusUnauthorized {
		e.t.Fatalf("GET /me with the phone token: %d %s", r.Status, r.Body)
	}
	_, _, err := e.svc.auth.AuthenticateMobile(context.Background(), s.WidgetToken)
	return r.Status == http.StatusOK, err == nil
}

func TestListAndRevokePhones(t *testing.T) {
	e := newTestEnv(t)
	first := e.pair("viewer", "first", "android")
	second := e.pair("viewer", "second", "ios")
	other := e.pair("operator", "theirs", "ios")
	e.bearer(first.Token, "PUT", "/api/v1/mobile/push", pushBody("fcm", "tok-1", "", "warning", "full")).mustStatus(http.StatusOK)

	var list deviceList
	viewerCookie := e.login("viewer")
	e.withCookie(viewerCookie, "GET", "/api/v1/me/mobile-devices", nil).mustStatus(http.StatusOK).JSON(&list)
	if len(list.Items) != 2 || list.NextCursor != nil || list.Items[0].Name != "first" || !list.Items[0].PushEnabled ||
		list.Items[1].PushEnabled || list.Items[0].Current || list.Items[1].Current {
		t.Fatalf("cookie list = %+v", list)
	}
	if strings.Contains(string(e.withCookie(viewerCookie, "GET", "/api/v1/me/mobile-devices", nil).Body), "tok-1") {
		t.Fatal("the list leaks the push token")
	}
	e.bearer(second.Token, "GET", "/api/v1/me/mobile-devices", nil).mustStatus(http.StatusOK).JSON(&list)
	if list.Items[0].Current || !list.Items[1].Current {
		t.Fatalf("phone list = %+v; want the second phone marked current", list)
	}
	// An API token lists the phones as well, none of them current.
	e.as(auth.RoleViewer, "GET", "/api/v1/me/mobile-devices", nil).mustStatus(http.StatusOK).JSON(&list)
	if len(list.Items) != 2 || list.Items[0].Current || list.Items[1].Current {
		t.Fatalf("API token list = %+v", list)
	}

	if p, w := e.tokensWork(first); !p || !w {
		t.Fatalf("before the revoke: phone token works %v, widget token works %v", p, w)
	}
	path := "/api/v1/me/mobile-devices/" + itoa(first.DeviceID)
	if r := e.Do(auth.RoleViewer, "DELETE", path, nil); r.Status != 403 || r.ErrorCode() != "session_required" {
		t.Fatalf("revoke with an API token: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.bearer(second.Token, "DELETE", path, nil); r.Status != 403 || r.ErrorCode() != "session_required" {
		t.Fatalf("revoke with a phone token: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.withCookie(e.login("operator"), "DELETE", path, nil); r.Status != 404 || r.ErrorCode() != "not_found" {
		t.Fatalf("revoke another user's phone: %d %q", r.Status, r.ErrorCode())
	}
	e.withCookie(viewerCookie, "DELETE", path, nil).mustStatus(http.StatusNoContent)
	if p, w := e.tokensWork(first); p || w {
		t.Fatalf("after the revoke: phone token works %v, widget token works %v", p, w)
	}
	if r := e.bearer(first.Token, "GET", "/api/v1/me", nil); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("revoked phone token: %d %q", r.Status, r.ErrorCode())
	}
	e.bearer(second.Token, "GET", "/api/v1/me", nil).mustStatus(http.StatusOK)
	e.bearer(other.Token, "GET", "/api/v1/me", nil).mustStatus(http.StatusOK)
	if a := e.auditHas("mobile.revoke", first.Token, first.WidgetToken, "tok-1"); a == nil || a.Username != "viewer" ||
		a.Target != "mobile_device:"+itoa(first.DeviceID) {
		t.Fatalf("audit entry = %+v", a)
	}
	if r := e.withCookie(viewerCookie, "DELETE", path, nil); r.Status != 404 || r.ErrorCode() != "not_found" {
		t.Fatalf("second revoke: %d %q", r.Status, r.ErrorCode())
	}
}

// Path ids follow api.ParseID (preflight A13): a non-canonical spelling of
// an existing phone's id is 404 and removes nothing.
func TestRevokeRefusesNonCanonicalIDs(t *testing.T) {
	e := newTestEnv(t)
	phone := e.pair("viewer", "p", "android")
	cookie := e.login("viewer")
	id := itoa(phone.DeviceID)
	for _, bad := range []string{"0" + id, "+" + id, id + ".0", "0x" + id, "0", "-1", "9223372036854775808"} {
		if r := e.withCookie(cookie, "DELETE", "/api/v1/me/mobile-devices/"+bad, nil); r.Status != 404 || r.ErrorCode() != "not_found" {
			t.Errorf("DELETE /me/mobile-devices/%s: %d %q; want 404 not_found", bad, r.Status, r.ErrorCode())
		}
	}
	e.bearer(phone.Token, "GET", "/api/v1/me", nil).mustStatus(http.StatusOK)
}

func TestSignOutRemovesThePhone(t *testing.T) {
	e := newTestEnv(t)
	phone := e.pair("viewer", "p", "android")
	kept := e.pair("viewer", "kept", "ios")
	e.bearer(phone.Token, "PUT", "/api/v1/mobile/push", pushBody("fcm", "tok-p", "", "warning", "full")).mustStatus(http.StatusOK)
	e.bearer(phone.Token, "DELETE", "/api/v1/mobile/self", nil).mustStatus(http.StatusNoContent)
	if p, w := e.tokensWork(phone); p || w {
		t.Fatalf("after sign-out: phone token works %v, widget token works %v", p, w)
	}
	if r := e.bearer(phone.Token, "DELETE", "/api/v1/mobile/self", nil); r.Status != 401 {
		t.Fatalf("second sign-out: %d %q", r.Status, r.ErrorCode())
	}
	devs, err := e.Store.ListMobileDevices(context.Background(), e.UserID(auth.RoleViewer))
	if err != nil || len(devs) != 1 || devs[0].ID != kept.DeviceID {
		t.Fatalf("phones after sign-out: %+v, %v; want only the kept one", devs, err)
	}
	a := e.auditHas("mobile.sign_out", phone.Token, phone.WidgetToken, "tok-p")
	if a == nil || a.Username != "viewer" || a.Target != "mobile_device:"+itoa(phone.DeviceID) || a.Detail != `{"name":"p"}` {
		t.Fatalf("sign-out audit entry = %+v", a)
	}
	e.bearer(kept.Token, "GET", "/api/v1/me", nil).mustStatus(http.StatusOK)
}

func TestReadOnlyTokenCannotChangePhones(t *testing.T) {
	e := newTestEnv(t)
	phone := e.pair("admin", "p", "ios") // the read-only token belongs to the admin
	users := "/api/v1/users/" + itoa(e.UserID(hubtest.ReadOnly)) + "/mobile-devices"
	for _, path := range []string{"/api/v1/me/mobile-devices/" + itoa(phone.DeviceID), users + "/" + itoa(phone.DeviceID)} {
		if r := e.Do(hubtest.ReadOnly, "DELETE", path, nil); r.Status != 403 || r.ErrorCode() != "read_only_token" {
			t.Fatalf("read-only token on DELETE %s: %d %q", path, r.Status, r.ErrorCode())
		}
	}
	e.as(hubtest.ReadOnly, "GET", "/api/v1/me/mobile-devices", nil).mustStatus(http.StatusOK)
	e.as(hubtest.ReadOnly, "GET", users, nil).mustStatus(http.StatusOK)
	e.bearer(phone.Token, "GET", "/api/v1/me", nil).mustStatus(http.StatusOK)
}

// as sends the request with the role's API token (hubtest.Do).
func (e *testEnv) as(role auth.Role, method, path string, body any) *resp {
	return &resp{Response: e.Do(role, method, path, body), t: e.t}
}

// An administrator can list and remove any user's phones (Task 6
// amendment 4); the owner's own routes stay limited to the owner.
func TestAdminListsAndRevokesAUsersPhones(t *testing.T) {
	e := newTestEnv(t)
	viewerID := e.UserID(auth.RoleViewer)
	first := e.pair("viewer", "first", "android")
	second := e.pair("viewer", "second", "ios")
	mine := e.pair("admin", "mine", "ios")
	e.bearer(first.Token, "PUT", "/api/v1/mobile/push", pushBody("fcm", "tok-a", "", "warning", "full")).mustStatus(http.StatusOK)
	listPath := "/api/v1/users/" + itoa(viewerID) + "/mobile-devices"

	var list deviceList
	e.as(auth.RoleAdmin, "GET", listPath, nil).mustStatus(http.StatusOK).JSON(&list)
	if len(list.Items) != 2 || list.NextCursor != nil || list.Items[0].ID != first.DeviceID || !list.Items[0].PushEnabled ||
		list.Items[1].ID != second.DeviceID || list.Items[0].Current || list.Items[1].Current {
		t.Fatalf("admin's list of the viewer's phones = %+v", list)
	}
	if strings.Contains(string(e.Do(auth.RoleAdmin, "GET", listPath, nil).Body), "tok-a") {
		t.Fatal("the list leaks the push token")
	}
	// The admin's own phone is current in the list of the admin's phones.
	e.bearer(mine.Token, "GET", "/api/v1/users/"+itoa(e.UserID(auth.RoleAdmin))+"/mobile-devices", nil).
		mustStatus(http.StatusOK).JSON(&list)
	if len(list.Items) != 1 || !list.Items[0].Current {
		t.Fatalf("admin's own list = %+v", list)
	}
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator} {
		if r := e.Do(role, "GET", listPath, nil); r.Status != 403 || r.ErrorCode() != "forbidden" {
			t.Fatalf("%s listing a user's phones: %d %q", role, r.Status, r.ErrorCode())
		}
	}
	if r := e.Do(auth.RoleAdmin, "GET", "/api/v1/users/999/mobile-devices", nil); r.Status != 404 || r.ErrorCode() != "not_found" {
		t.Fatalf("phones of a missing user: %d %q", r.Status, r.ErrorCode())
	}

	path := listPath + "/" + itoa(first.DeviceID)
	adminCookie := e.login("admin")
	if r := e.Do(auth.RoleAdmin, "DELETE", path, nil); r.Status != 403 || r.ErrorCode() != "session_required" {
		t.Fatalf("admin revoke with an API token: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.withCookie(e.login("operator"), "DELETE", path, nil); r.Status != 403 || r.ErrorCode() != "forbidden" {
		t.Fatalf("operator revoke: %d %q", r.Status, r.ErrorCode())
	}
	// The phone must belong to the user in the path.
	wrongUser := "/api/v1/users/" + itoa(e.UserID(auth.RoleOperator)) + "/mobile-devices/" + itoa(first.DeviceID)
	if r := e.withCookie(adminCookie, "DELETE", wrongUser, nil); r.Status != 404 || r.ErrorCode() != "not_found" {
		t.Fatalf("revoke under the wrong user: %d %q", r.Status, r.ErrorCode())
	}
	for _, bad := range []string{"0" + itoa(first.DeviceID), "+" + itoa(first.DeviceID), "0", "x"} {
		if r := e.withCookie(adminCookie, "DELETE", listPath+"/"+bad, nil); r.Status != 404 || r.ErrorCode() != "not_found" {
			t.Errorf("DELETE %s/%s: %d %q; want 404 not_found", listPath, bad, r.Status, r.ErrorCode())
		}
	}
	if p, w := e.tokensWork(first); !p || !w {
		t.Fatalf("before the revoke: phone token works %v, widget token works %v", p, w)
	}

	e.withCookie(adminCookie, "DELETE", path, nil).mustStatus(http.StatusNoContent)
	if p, w := e.tokensWork(first); p || w {
		t.Fatalf("after the admin's revoke: phone token works %v, widget token works %v", p, w)
	}
	e.bearer(second.Token, "GET", "/api/v1/me", nil).mustStatus(http.StatusOK)
	a := e.auditHas("mobile.revoke", first.Token, first.WidgetToken, "tok-a")
	if a == nil || a.Username != "admin" || a.Target != "mobile_device:"+itoa(first.DeviceID) ||
		a.Detail != `{"user_id":`+itoa(viewerID)+`}` {
		t.Fatalf("audit entry = %+v", a)
	}
	if r := e.withCookie(adminCookie, "DELETE", path, nil); r.Status != 404 || r.ErrorCode() != "not_found" {
		t.Fatalf("second revoke: %d %q", r.Status, r.ErrorCode())
	}
}

// push_available is per user: only an enabled app channel with a usable
// relay whose user_ids is empty or names the phone's user counts.
func TestPushAvailableFollowsTheChannelsUsers(t *testing.T) {
	e := newTestEnv(t)
	phone := e.pair("viewer", "Pixel", "android")
	status := func() bool {
		t.Helper()
		var st pushStatus
		e.bearer(phone.Token, "PUT", "/api/v1/mobile/push", pushBody("fcm", "tok", "", "info", "full")).
			mustStatus(http.StatusOK).JSON(&st)
		return st.PushAvailable
	}
	e.addAppChannel("admins", `{"user_ids":[`+itoa(e.UserID(auth.RoleAdmin))+`],"relay":"https://relay.example.com"}`, true)
	e.addAppChannel("off", `{"user_ids":[],"relay":"https://relay.example.com"}`, false)
	e.addAppChannel("no relay", `{"user_ids":[]}`, true)
	if status() {
		t.Fatal("push_available although no usable enabled channel names the viewer")
	}
	var login session
	e.anon("POST", "/api/v1/mobile/login", loginBody("admin", hubtest.Password)).mustStatus(http.StatusOK).JSON(&login)
	if !login.Hub.PushAvailable {
		t.Fatal("the admin named by a channel was told push is off")
	}
	e.addAppChannel("viewer", `{"user_ids":[`+itoa(e.UserID(auth.RoleViewer))+`],"relay":"https://relay.example.com"}`, true)
	if !status() {
		t.Fatal("push_available false although a channel names the viewer")
	}
}
