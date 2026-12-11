package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// The traffic ledger is wired into serve: its routes are mounted on the API
// server, and an agent's report reaches it through a.reportSinks, is written
// by the recorder task (RunRecorder) and shows up in GET .../traffic.
func TestServeCountsReportedTraffic(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	plain, hash := ingest.NewToken(ingest.PrefixDevice)
	st, err := store.Open(context.Background(), filepath.Join(dir, "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateDevice(context.Background(), "vps-1", "", hash, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	s := startServe(t, dir)
	base := "http://" + s.addr
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	resp, err := c.Post(base+"/api/v1/setup", "application/json", strings.NewReader(setupJSON(t, dir)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/v1/setup = %d", resp.StatusCode)
	}

	trafficURL := fmt.Sprintf("%s/api/v1/devices/%d/traffic", base, id)
	req, _ := http.NewRequest(http.MethodPut, trafficURL, strings.NewReader(`{"cycle_kind":"manual"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	resp, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT %s = %d", trafficURL, resp.StatusCode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*waitTimeout) // outlives the poll deadline
	defer cancel()
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+plain)
	ws, _, err := websocket.Dial(ctx, "ws://"+s.addr+"/ws/agent", &websocket.DialOptions{
		HTTPHeader: hdr, Subprotocols: []string{ovpv1.Subprotocol}})
	if err != nil {
		t.Fatalf("dial /ws/agent: %v", err)
	}
	defer ws.CloseNow()
	send := func(m *ovpv1.AgentMessage) {
		t.Helper()
		b, err := proto.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := ws.Write(ctx, websocket.MessageBinary, b); err != nil {
			t.Fatalf("send: %v", err)
		}
	}
	send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hello{Hello: &ovpv1.Hello{
		Protocol: ovpv1.ProtocolVersion, AgentVersion: "0.3.0", InstallType: "binary", Hostname: "vps-1",
		Os: "linux", Arch: "amd64", Platform: "ubuntu 24.04", Kernel: "6.8.0",
	}}})
	_, data, err := ws.Read(ctx)
	if err != nil {
		t.Fatalf("no welcome: %v", err)
	}
	var welcome ovpv1.HubMessage
	if err := proto.Unmarshal(data, &welcome); err != nil || welcome.GetWelcome().GetDeviceId() != id {
		t.Fatalf("first frame = %v (%v), want a welcome for device %d", &welcome, err, id)
	}
	// Keep reading, so the hub's pings are answered; the frames are not needed.
	go func() {
		for {
			if _, _, err := ws.Read(ctx); err != nil {
				return
			}
		}
	}()

	// The first recorded report only sets the counter baseline, and reports
	// queued together are merged, so keep reporting growing counters (rx by
	// 100, tx by 200 each time) until the ledger has counted some traffic.
	type usage struct {
		Configured bool `json:"configured"`
		Usage      *struct {
			RXBytes int64 `json:"rx_bytes"`
			TXBytes int64 `json:"tx_bytes"`
		} `json:"usage"`
	}
	deadline := time.Now().Add(waitTimeout)
	for i := 0; ; i++ {
		send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Report{Report: &ovpv1.Report{
			Samples: []*ovpv1.Sample{
				{Metric: metrics.NetRxTotal, Value: float64(1000 + 100*i)},
				{Metric: metrics.NetTxTotal, Value: float64(5000 + 200*i)},
			},
		}}})
		code, _, body := httpGet(t, c, trafficURL)
		var u usage
		if code != http.StatusOK || json.Unmarshal([]byte(body), &u) != nil || !u.Configured || u.Usage == nil {
			t.Fatalf("GET %s = %d %s", trafficURL, code, body)
		}
		if rx := u.Usage.RXBytes; rx > 0 {
			if rx%100 != 0 || u.Usage.TXBytes != 2*rx {
				t.Fatalf("counted rx %d, tx %d; want a multiple of 100 and twice as much tx", rx, u.Usage.TXBytes)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the reported traffic never reached the ledger; last usage %s", body)
		}
		time.Sleep(50 * time.Millisecond) // polling the real-time recorder task
	}

	ws.Close(websocket.StatusNormalClosure, "")
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}
