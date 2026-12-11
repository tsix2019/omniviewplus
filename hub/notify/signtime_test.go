package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// Feishu and DingTalk reject a signature whose timestamp is more than an hour
// off. A message that waited in the queue (or between retries) carries an old
// At, so the signature must use the time of each attempt instead.
func TestSignedChannelsSignWithAttemptTime(t *testing.T) {
	for _, typ := range []string{"feishu", "dingtalk"} {
		t.Run(typ, func(t *testing.T) {
			e := newDispEnv(t)
			type hit struct {
				query url.Values
				body  map[string]any
			}
			hits := make(chan hit, 4)
			var n atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				var body map[string]any
				_ = json.Unmarshal(raw, &body)
				hits <- hit{query: r.URL.Query(), body: body}
				if n.Add(1) == 1 {
					w.WriteHeader(http.StatusInternalServerError) // the first attempt fails
					return
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"code":0,"errcode":0,"msg":"ok","errmsg":"ok"}`)
			}))
			defer srv.Close()

			cfg := json.RawMessage(`{"webhook":"` + srv.URL + `/hook?access_token=T","secret":"s3"}`)
			enc, err := e.d.SealConfig(cfg)
			if err != nil {
				t.Fatal(err)
			}
			id, err := e.st.CreateChannel(context.Background(), &store.Channel{Name: typ, Type: typ, ConfigEnc: enc, Enabled: true, MinSeverity: "info", CreatedAt: 1})
			if err != nil {
				t.Fatal(err)
			}

			// The alert fired two hours ago; the message only goes out now.
			at := e.clk.Now().Add(-2 * time.Hour)
			e.d.Send([]int64{id}, Message{Event: EventFired, Severity: "critical", Title: "t", At: at})

			check := func(h hit, want time.Time) {
				t.Helper()
				switch typ {
				case "feishu":
					ts, _ := h.body["timestamp"].(string)
					if ts != strconv.FormatInt(want.Unix(), 10) || h.body["sign"] != feishuSign("s3", want.Unix()) {
						t.Fatalf("feishu signed with timestamp %s, sign %v; want %d (attempt time), not %d (At)", ts, h.body["sign"], want.Unix(), at.Unix())
					}
				case "dingtalk":
					ts := h.query.Get("timestamp")
					if ts != strconv.FormatInt(want.UnixMilli(), 10) || h.query.Get("sign") != dingtalkSign("s3", want.UnixMilli()) {
						t.Fatalf("dingtalk signed with timestamp %s; want %d (attempt time), not %d (At)", ts, want.UnixMilli(), at.UnixMilli())
					}
				}
			}
			check(recv(t, hits), e.clk.Now())
			if d := recv(t, e.clk.afters); d != 2*time.Second {
				t.Fatalf("backoff = %v", d)
			}
			e.clk.Advance(2 * time.Second)
			check(recv(t, hits), e.clk.Now()) // the retry signs with its own time
		})
	}
}
