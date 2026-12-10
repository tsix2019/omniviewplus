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
	got, err = MergeMasked(json.RawMessage(`{"host":"h","port":465,"password":"********","to":["a@x"]}`),
		json.RawMessage(`{"host":"old","port":25,"password":"pw","to":["b@x"]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"host": "h", "port": float64(465), "password": "pw", "to": []any{"a@x"}}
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

func TestMaskConfigUnparseableURLNeverLeaks(t *testing.T) {
	got := asMap(t, MaskConfig(json.RawMessage(`{"webhook":"https://h/%zz/secrettoken"}`)))
	if got["webhook"] != Mask {
		t.Fatalf("unparseable url not masked: %v", got["webhook"])
	}
}
