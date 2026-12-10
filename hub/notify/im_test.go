package notify

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func mustChannel(t *testing.T, typ string) Channel {
	t.Helper()
	c, ok := Get(typ)
	if !ok {
		t.Fatalf("channel type %q not registered", typ)
	}
	return c
}

func TestFeishuSend(t *testing.T) {
	ch := mustChannel(t, "feishu")
	srv, got := captureServer(t, 200, `{"code":0,"msg":"success","data":{}}`)

	// Without a secret: no timestamp, no sign.
	cfg := json.RawMessage(`{"webhook":"` + srv.URL + `/open-apis/bot/v2/hook/abc"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/open-apis/bot/v2/hook/abc" {
		t.Fatalf("unexpected request line: %s %s", req.Method, req.Path)
	}
	if want := `{"msg_type":"text","content":{"text":"` + sampleTextJSON + `"}}`; req.Body != want {
		t.Fatalf("body:\n got %s\nwant %s", req.Body, want)
	}

	// With a secret: timestamp in seconds as a string, sign per the official algorithm.
	cfg = json.RawMessage(`{"webhook":"` + srv.URL + `/open-apis/bot/v2/hook/abc","secret":"test-secret"}`)
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send signed: %v", err)
	}
	req = recv(t, got)
	want := `{"timestamp":"1800000000","sign":"6sl7EThOruPMfgQjyzlOwULjAUpMjt7LI8zFW2aOXhM=","msg_type":"text","content":{"text":"` + sampleTextJSON + `"}}`
	if req.Body != want {
		t.Fatalf("signed body:\n got %s\nwant %s", req.Body, want)
	}
}

func TestFeishuErrors(t *testing.T) {
	ch := mustChannel(t, "feishu")
	srv, _ := captureServer(t, 200, `{"code":19021,"msg":"sign match fail or timestamp is not within one hour from current time"}`)
	cfg := json.RawMessage(`{"webhook":"` + srv.URL + `/hook/abc","secret":"wrong"}`)
	err := ch.Send(context.Background(), cfg, sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "19021") {
		t.Fatalf("code 19021 not reported: %v", err)
	}
	srv500, _ := captureServer(t, 500, `oops`)
	if err := ch.Send(context.Background(), json.RawMessage(`{"webhook":"`+srv500.URL+`"}`), sampleMsg); err == nil {
		t.Fatal("http 500 accepted")
	}
	for _, bad := range []string{`{}`, `{"webhook":"ftp://x"}`, `{"webhook":"https://x/y","extra":1}`, `not json`} {
		if err := ch.Validate(json.RawMessage(bad)); err == nil {
			t.Errorf("accepted config %s", bad)
		}
	}
}

func TestWecomSend(t *testing.T) {
	ch := mustChannel(t, "wecom")
	srv, got := captureServer(t, 200, `{"errcode":0,"errmsg":"ok"}`)
	cfg := json.RawMessage(`{"webhook":"` + srv.URL + `/cgi-bin/webhook/send?key=K1"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/cgi-bin/webhook/send" || req.RawQuery != "key=K1" {
		t.Fatalf("unexpected request line: %s %s?%s", req.Method, req.Path, req.RawQuery)
	}
	if want := `{"msgtype":"text","text":{"content":"` + sampleTextJSON + `"}}`; req.Body != want {
		t.Fatalf("body:\n got %s\nwant %s", req.Body, want)
	}

	// The documented limit for text content is 2048 bytes.
	long := sampleMsg
	long.Body = strings.Repeat("磁盘", 2000)
	if err := ch.Send(context.Background(), cfg, long); err != nil {
		t.Fatalf("send long: %v", err)
	}
	var body struct {
		Text struct {
			Content string `json:"content"`
		} `json:"text"`
	}
	if err := json.Unmarshal([]byte(recv(t, got).Body), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Text.Content) > 2048 || !strings.HasSuffix(body.Text.Content, "...") {
		t.Fatalf("content not truncated: %d bytes", len(body.Text.Content))
	}
}

func TestWecomErrors(t *testing.T) {
	ch := mustChannel(t, "wecom")
	srv, _ := captureServer(t, 200, `{"errcode":93000,"errmsg":"invalid webhook url"}`)
	err := ch.Send(context.Background(), json.RawMessage(`{"webhook":"`+srv.URL+`/send?key=bad"}`), sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "93000") {
		t.Fatalf("errcode not reported: %v", err)
	}
	if err := ch.Validate(json.RawMessage(`{"webhook":""}`)); err == nil {
		t.Error("empty webhook accepted")
	}
	if err := ch.Validate(json.RawMessage(`{"webhook":"https://x/y","secret":"s"}`)); err == nil {
		t.Error("unknown field accepted")
	}
}

func TestDingtalkSend(t *testing.T) {
	ch := mustChannel(t, "dingtalk")
	srv, got := captureServer(t, 200, `{"errcode":0,"errmsg":"ok"}`)

	cfg := json.RawMessage(`{"webhook":"` + srv.URL + `/robot/send?access_token=T1"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/robot/send" || req.RawQuery != "access_token=T1" {
		t.Fatalf("unexpected request line: %s %s?%s", req.Method, req.Path, req.RawQuery)
	}
	if want := `{"msgtype":"text","text":{"content":"` + sampleTextJSON + `"}}`; req.Body != want {
		t.Fatalf("body:\n got %s\nwant %s", req.Body, want)
	}

	// With a secret: timestamp in milliseconds and the URL-encoded signature are appended.
	cfg = json.RawMessage(`{"webhook":"` + srv.URL + `/robot/send?access_token=T1","secret":"SECtest"}`)
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send signed: %v", err)
	}
	req = recv(t, got)
	want := "access_token=T1&sign=ZAd9Sq5C0S2ByQxP%2F0ho5EcwLyPZrxc5IYmuYxebCjs%3D&timestamp=1800000000000"
	if req.RawQuery != want {
		t.Fatalf("signed query:\n got %s\nwant %s", req.RawQuery, want)
	}
}

func TestDingtalkErrors(t *testing.T) {
	ch := mustChannel(t, "dingtalk")
	srv, _ := captureServer(t, 200, `{"errcode":310000,"errmsg":"sign not match"}`)
	err := ch.Send(context.Background(), json.RawMessage(`{"webhook":"`+srv.URL+`/robot/send?access_token=T1","secret":"x"}`), sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "310000") {
		t.Fatalf("errcode not reported: %v", err)
	}
	if err := ch.Validate(json.RawMessage(`{"webhook":"oapi.dingtalk.com/robot/send"}`)); err == nil {
		t.Error("URL without scheme accepted")
	}
}
