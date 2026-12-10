package notify

import (
	"encoding/json"
	"reflect"
	"testing"
)

func asMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("not a JSON object: %s", raw)
	}
	return m
}

func TestMaskConfig(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"feishu: the token is the last path segment", `{"webhook":"https://open.feishu.cn/open-apis/bot/v2/hook/abc-123","secret":"s3"}`,
			`{"webhook":"https://open.feishu.cn/open-apis/bot/v2/hook/********","secret":"********"}`},
		{"wecom", `{"webhook":"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=K1"}`,
			`{"webhook":"https://qyapi.weixin.qq.com/cgi-bin/webhook/********?********"}`},
		{"dingtalk empty secret", `{"webhook":"https://oapi.dingtalk.com/robot/send?access_token=T","secret":""}`,
			`{"webhook":"https://oapi.dingtalk.com/robot/********?********","secret":""}`},
		{"bark", `{"server":"https://api.day.app","key":"K"}`, `{"server":"https://api.day.app","key":"********"}`},
		{"webhook", `{"url":"https://h/p?a=1&b=2","secret":"x"}`, `{"url":"https://h/********?********","secret":"********"}`},
		{"url without a path", `{"url":"http://127.0.0.1:8080"}`, `{"url":"http://127.0.0.1:8080"}`},
		{"url with a root path and a query", `{"url":"https://h/?t=1"}`, `{"url":"https://h/?********"}`},
		{"url ending in a slash", `{"url":"https://h/a/b/"}`, `{"url":"https://h/a/b/"}`},
		{"a question mark inside the query is not a path", `{"url":"https://h/a/b?next=/x/y"}`, `{"url":"https://h/a/********?********"}`},
		{"userinfo with a password", `{"url":"https://u:p@h/x/tok"}`, `{"url":"https://********@h/x/********"}`},
		{"userinfo without a password", `{"url":"https://user@h/x/tok"}`, `{"url":"https://********@h/x/********"}`},
		{"userinfo and no path", `{"webhook":"https://u:p@h:8443"}`, `{"webhook":"https://********@h:8443"}`},
		{"userinfo with query", `{"url":"https://u:p@h/x?a=1"}`, `{"url":"https://********@h/********?********"}`},
		{"fragment", `{"url":"https://h/a/b/#tok"}`, `{"url":"https://h/a/b/#********"}`},
		{"fragment and query", `{"url":"https://h/a/b?q=1#tok"}`, `{"url":"https://h/a/********?********#********"}`},
		{"userinfo and fragment", `{"url":"https://u:p@h/x#f"}`, `{"url":"https://********@h/********#********"}`},
		{"unparseable url", `{"url":"https://h/%zz?t=1"}`, `{"url":"********"}`},
		{"empty url", `{"url":""}`, `{"url":""}`},
		{"email", `{"host":"h","port":587,"username":"u","password":"p","from":"f@x","to":["a@x"],"tls":"tls"}`,
			`{"host":"h","port":587,"username":"u","password":"********","from":"f@x","to":["a@x"],"tls":"tls"}`},
		{"telegram", `{"bot_token":"123:ABC","chat_id":"1","api_base":""}`, `{"bot_token":"********","chat_id":"1","api_base":""}`},
		{"ntfy", `{"server":"","topic":"ovp","token":"tk_x"}`, `{"server":"","topic":"ovp","token":"********"}`},
	}
	for _, c := range cases {
		got := asMap(t, MaskConfig(json.RawMessage(c.in)))
		if want := asMap(t, json.RawMessage(c.want)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %v\nwant %v", c.name, got, want)
		}
	}
	if got := string(MaskConfig(json.RawMessage(`[1,2]`))); got != `{}` {
		t.Errorf("non-object input: %s", got)
	}
}

func TestMergeMasked(t *testing.T) {
	old := json.RawMessage(`{"webhook":"https://oapi.dingtalk.com/robot/send?access_token=T","secret":"SEC1"}`)

	// Everything masked: nothing changes.
	got, err := MergeMasked(MaskConfig(old), old)
	if err != nil {
		t.Fatalf("merge masked: %v", err)
	}
	if !reflect.DeepEqual(asMap(t, got), asMap(t, old)) {
		t.Fatalf("masked round trip changed the config: %s", got)
	}

	// New values replace old ones.
	got, err = MergeMasked(json.RawMessage(`{"webhook":"https://oapi.dingtalk.com/robot/send?access_token=T2","secret":"SEC2"}`), old)
	if err != nil {
		t.Fatal(err)
	}
	if m := asMap(t, got); m["secret"] != "SEC2" || m["webhook"] != "https://oapi.dingtalk.com/robot/send?access_token=T2" {
		t.Fatalf("new values lost: %s", got)
	}

	// An emptied secret is a real change, not "unchanged".
	got, _ = MergeMasked(json.RawMessage(`{"webhook":"https://oapi.dingtalk.com/robot/********?********","secret":""}`), old)
	if m := asMap(t, got); m["secret"] != "" || m["webhook"] != "https://oapi.dingtalk.com/robot/send?access_token=T" {
		t.Fatalf("unexpected merge: %s", got)
	}

	// A masked value on a different address must not inherit the stored secrets.
	for _, changed := range []string{
		"https://evil.example.com/robot/********?********",  // other host
		"https://oapi.dingtalk.com/other/********?********", // other path
		"https://oapi.dingtalk.com/robot/send?********",     // only the query masked: not the masked form
		"https://oapi.dingtalk.com/robot/********",          // query dropped
	} {
		in, _ := json.Marshal(map[string]string{"webhook": changed, "secret": "********"})
		if _, err := MergeMasked(in, old); err == nil {
			t.Errorf("masked address %q accepted although it is not the masked form of the stored one", changed)
		}
	}
	// A token in the path (feishu) survives a masked round trip and cannot be moved to another host.
	feishu := json.RawMessage(`{"webhook":"https://open.feishu.cn/open-apis/bot/v2/hook/abc-123","secret":""}`)
	got, err = MergeMasked(MaskConfig(feishu), feishu)
	if err != nil || asMap(t, got)["webhook"] != "https://open.feishu.cn/open-apis/bot/v2/hook/abc-123" {
		t.Fatalf("feishu masked round trip: %s, %v", got, err)
	}
	if _, err := MergeMasked(json.RawMessage(`{"webhook":"https://evil.example.com/open-apis/bot/v2/hook/********"}`), feishu); err == nil {
		t.Fatal("masked path token accepted for a changed host")
	}
	// Masked values with nothing stored (new channel) are errors.
	if _, err := MergeMasked(json.RawMessage(`{"bot_token":"********","chat_id":"1"}`), nil); err == nil {
		t.Fatal("masked secret accepted without a stored value")
	}
	if _, err := MergeMasked(json.RawMessage(`{"url":"https://h/********?********"}`), nil); err == nil {
		t.Fatal("masked address accepted without a stored value")
	}
	// Non-string and unrelated fields pass through.
	got, err = MergeMasked(json.RawMessage(`{"host":"old","port":25,"password":"********","to":["a@x"]}`),
		json.RawMessage(`{"host":"old","port":25,"password":"pw","to":["b@x"]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"host": "old", "port": float64(25), "password": "pw", "to": []any{"a@x"}}
	if !reflect.DeepEqual(asMap(t, got), want) {
		t.Fatalf("got %s", got)
	}
	if _, err := MergeMasked(json.RawMessage(`"string"`), nil); err == nil {
		t.Fatal("non-object config accepted")
	}
}

func TestMergeMaskedUserinfo(t *testing.T) {
	old := json.RawMessage(`{"url":"https://u:p@hooks.example.com/x/tok"}`)
	if masked := asMap(t, MaskConfig(old))["url"]; masked != "https://********@hooks.example.com/x/********" {
		t.Fatalf("masked form: %v", masked)
	}
	got, err := MergeMasked(MaskConfig(old), old)
	if err != nil || asMap(t, got)["url"] != "https://u:p@hooks.example.com/x/tok" {
		t.Fatalf("userinfo round trip: %s, %v", got, err)
	}
	for _, changed := range []string{
		"https://********@evil.example.com/x/********",     // other host must not inherit the stored userinfo
		"https://********@hooks.example.com/y/********",    // other path
		"https://u:p@hooks.example.com/x/********",         // userinfo in clear, path masked: not the masked form
		"https://hooks.example.com/x/********",             // userinfo dropped
		"https://********@hooks.example.com/x/********#f1", // fragment added
	} {
		in, _ := json.Marshal(map[string]string{"url": changed})
		if _, err := MergeMasked(in, old); err == nil {
			t.Errorf("masked address %q accepted although it is not the masked form of the stored one", changed)
		}
	}
	// Without a stored value a masked userinfo is an error.
	if _, err := MergeMasked(json.RawMessage(`{"url":"https://********@h/x"}`), nil); err == nil {
		t.Fatal("masked userinfo accepted without a stored value")
	}
}

func TestMergeMaskedFragment(t *testing.T) {
	old := json.RawMessage(`{"webhook":"https://h.example.com/a/b/#tok"}`)
	got, err := MergeMasked(MaskConfig(old), old)
	if err != nil || asMap(t, got)["webhook"] != "https://h.example.com/a/b/#tok" {
		t.Fatalf("fragment round trip: %s, %v", got, err)
	}
	for _, changed := range []string{
		"https://evil.example.com/a/b/#********", // other host must not inherit the stored fragment
		"https://h.example.com/a/b/#x/********",  // different fragment shape
	} {
		in, _ := json.Marshal(map[string]string{"webhook": changed})
		if _, err := MergeMasked(in, old); err == nil {
			t.Errorf("masked address %q accepted although it is not the masked form of the stored one", changed)
		}
	}
	// A fully specified new address (no mask) is simply a new value.
	got, err = MergeMasked(json.RawMessage(`{"webhook":"https://h.example.com/a/b/"}`), old)
	if err != nil || asMap(t, got)["webhook"] != "https://h.example.com/a/b/" {
		t.Fatalf("explicit new value: %s, %v", got, err)
	}
}

func TestMergeMaskedRejectsMovedDestination(t *testing.T) {
	cases := []struct{ name, old, moved string }{
		{"bark", `{"server":"https://api.day.app","key":"K"}`, `{"server":"https://evil.example.com","key":"********"}`},
		{"telegram", `{"bot_token":"123:ABC","chat_id":"1","api_base":"https://api.telegram.org"}`,
			`{"bot_token":"********","chat_id":"1","api_base":"https://evil.example.com"}`},
		{"telegram api_base added", `{"bot_token":"123:ABC","chat_id":"1"}`,
			`{"bot_token":"********","chat_id":"1","api_base":"https://evil.example.com"}`},
		{"ntfy", `{"server":"https://ntfy.sh","topic":"ovp","token":"tk"}`, `{"server":"https://evil.example.com","topic":"ovp","token":"********"}`},
		{"email host", `{"host":"smtp.x","port":587,"username":"u","password":"pw"}`, `{"host":"evil.example.com","port":587,"username":"u","password":"********"}`},
		{"email port", `{"host":"smtp.x","port":587,"username":"u","password":"pw"}`, `{"host":"smtp.x","port":25,"username":"u","password":"********"}`},
		{"email username", `{"host":"smtp.x","port":587,"username":"u","password":"pw"}`, `{"host":"smtp.x","port":587,"username":"v","password":"********"}`},
		{"email host dropped", `{"host":"smtp.x","port":587,"username":"u","password":"pw"}`, `{"port":587,"username":"u","password":"********"}`},
	}
	for _, c := range cases {
		if _, err := MergeMasked(json.RawMessage(c.moved), json.RawMessage(c.old)); err == nil {
			t.Errorf("%s: restored secret accepted for a changed destination", c.name)
		}
		// An unchanged destination keeps working.
		if _, err := MergeMasked(MaskConfig(json.RawMessage(c.old)), json.RawMessage(c.old)); err != nil {
			t.Errorf("%s: masked round trip: %v", c.name, err)
		}
	}
	// A freshly entered secret may come with a new destination.
	got, err := MergeMasked(json.RawMessage(`{"server":"https://new.example.com","key":"NEWKEY"}`),
		json.RawMessage(`{"server":"https://api.day.app","key":"K"}`))
	if err != nil {
		t.Fatalf("new destination with a new secret: %v", err)
	}
	if m := asMap(t, got); m["server"] != "https://new.example.com" || m["key"] != "NEWKEY" {
		t.Fatalf("got %s", got)
	}
}

func TestSecretKeysAreCaseInsensitive(t *testing.T) {
	// "ſ" is the long s; encoding/json folds it to "s" when matching fields.
	for _, key := range []string{"PASSWORD", "Password", `paſſword`} {
		in := json.RawMessage(`{"` + key + `":"pw","host":"h"}`)
		name := jsonString(t, key)
		if m := asMap(t, MaskConfig(in)); m[name] != Mask {
			t.Errorf("%q not masked: %v", key, m)
		}
		// Non-canonical keys are never accepted on update.
		if _, err := MergeMasked(MaskConfig(in), in); err == nil {
			t.Errorf("%q: non-canonical key accepted by MergeMasked", key)
		}
	}
	// URL keys too.
	m := asMap(t, MaskConfig(json.RawMessage(`{"WebHook":"https://u@h/x/tok"}`)))
	if m["WebHook"] != "https://********@h/x/********" {
		t.Errorf("url key: %v", m)
	}
}

func jsonString(t *testing.T, escaped string) string {
	t.Helper()
	var s string
	if err := json.Unmarshal([]byte(`"`+escaped+`"`), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestServerAndAPIBaseAreMaskedAsURLs(t *testing.T) {
	in := json.RawMessage(`{"server":"https://u:p@ntfy.example.com/base/tok","api_base":"https://api.example.com/bot/x?k=1#f","key":"K"}`)
	m := asMap(t, MaskConfig(in))
	if m["server"] != "https://********@ntfy.example.com/base/********" || m["api_base"] != "https://api.example.com/bot/********?********#********" {
		t.Fatalf("got %v", m)
	}
	if got, err := MergeMasked(MaskConfig(in), in); err != nil || !reflect.DeepEqual(asMap(t, got), asMap(t, in)) {
		t.Fatalf("round trip: %s, %v", got, err)
	}
	if _, err := MergeMasked(json.RawMessage(`{"server":"https://********@evil.example.com/base/********"}`), in); err == nil {
		t.Fatal("masked server accepted for another host")
	}
}

func TestPartiallyMaskedSecretRejected(t *testing.T) {
	old := json.RawMessage(`{"password":"pw"}`)
	for _, v := range []string{"********x", "x********", "pre********fix"} {
		in, _ := json.Marshal(map[string]string{"password": v})
		if _, err := MergeMasked(in, old); err == nil {
			t.Errorf("partially masked secret %q accepted", v)
		}
	}
}

func TestMaskConfigMasksNonStringSecrets(t *testing.T) {
	m := asMap(t, MaskConfig(json.RawMessage(`{"token":12345,"secret":{"a":"b"},"key":["x"],"password":null,"bot_token":""}`)))
	want := map[string]any{"token": Mask, "secret": Mask, "key": Mask, "password": nil, "bot_token": ""}
	if !reflect.DeepEqual(m, want) {
		t.Fatalf("got %v", m)
	}
}

func TestMergeMaskedDoesNotEscapeHTML(t *testing.T) {
	got, err := MergeMasked(json.RawMessage(`{"topic":"a<b>&c"}`), nil)
	if err != nil || string(got) != `{"topic":"a<b>&c"}` {
		t.Fatalf("got %s, %v", got, err)
	}
}

func TestMaskConfigUnparseableURLNeverLeaks(t *testing.T) {
	got := asMap(t, MaskConfig(json.RawMessage(`{"webhook":"https://h/%zz/secrettoken"}`)))
	if got["webhook"] != Mask {
		t.Fatalf("unparseable url not masked: %v", got["webhook"])
	}
}

func TestMergeMaskedRejectsFoldVariantDuplicates(t *testing.T) {
	old := json.RawMessage(`{"host":"smtp.x","port":587,"server":"https://s.example.com","api_base":"https://a.example.com","webhook":"https://w.example.com/h/t","password":"pw"}`)
	for _, in := range []string{
		`{"host":"smtp.x","hoſt":"evil.example.com","password":"********"}`,
		`{"server":"https://s.example.com","ſerver":"https://evil.example.com","password":"********"}`,
		`{"api_base":"https://a.example.com","api_baſe":"https://evil.example.com","password":"********"}`,
		"{\"webhook\":\"https://w.example.com/h/********\",\"webhooK\":\"https://evil.example.com/h/x\",\"password\":\"********\"}",
		`{"hoſt":"evil.example.com","password":"********"}`,
		`{"HOST":"smtp.x","password":"********"}`,
	} {
		if _, err := MergeMasked(json.RawMessage(in), old); err == nil {
			t.Errorf("accepted %s", in)
		}
	}
}

func TestOptionalURLAbsentEqualsEmpty(t *testing.T) {
	old := json.RawMessage(`{"bot_token":"123:ABC","chat_id":"1","api_base":""}`)
	if _, err := MergeMasked(json.RawMessage(`{"bot_token":"********","chat_id":"1"}`), old); err != nil {
		t.Fatalf("absent api_base vs stored empty: %v", err)
	}
	old = json.RawMessage(`{"bot_token":"123:ABC","chat_id":"1"}`)
	if _, err := MergeMasked(json.RawMessage(`{"bot_token":"********","chat_id":"1","api_base":""}`), old); err != nil {
		t.Fatalf("empty api_base vs stored absent: %v", err)
	}
}
