package ingest_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestJournalOverWebSocket(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	plain, hash := ingest.NewToken(ingest.PrefixDevice)
	id, err := st.CreateDevice(ctx, "nas", "", hash, "")
	if err != nil {
		t.Fatal(err)
	}
	hub := ingest.New(ingest.Options{Store: st, Clock: clock.Real(), ReportInterval: 3 * time.Second, HubVersion: "0.7.0-test"})
	srv := httptest.NewServer(hub)
	defer srv.Close()

	// Invalid values never reach the agent, whatever its capabilities.
	for _, c := range [][2]string{{"-f", ""}, {"a;b", ""}, {"", "loud"}} {
		if _, err := hub.OpenJournalLog(ctx, id, c[0], c[1], 10, true); !errors.Is(err, ingest.ErrInvalidLogRequest) {
			t.Fatalf("OpenJournalLog(%q, %q): err = %v, want ErrInvalidLogRequest", c[0], c[1], err)
		}
	}
	// An unknown device.
	if _, err := hub.OpenJournalLog(ctx, id+100, "", "", 10, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown device: err = %v, want store.ErrNotFound", err)
	}

	// An agent with only container logs: no journal.
	agent := p2Dial(t, ctx, srv.URL, plain, []string{"logs.container"})
	if _, err := hub.OpenJournalLog(ctx, id, "", "", 10, true); !errors.Is(err, ingest.ErrNoCapability) {
		t.Fatalf("without logs.journal: err = %v, want ErrNoCapability", err)
	}
	agent.c.Close(websocket.StatusNormalClosure, "")

	agent = p2Dial(t, ctx, srv.URL, plain, []string{"logs.journal"})
	defer agent.c.Close(websocket.StatusNormalClosure, "")
	stream, err := hub.OpenJournalLog(ctx, id, "ssh.service", "warning", 30, true)
	if err != nil {
		t.Fatalf("OpenJournalLog: %v", err)
	}
	req := agent.until("LogRequest", func(m *ovpv1.HubMessage) bool { return m.GetLogRequest() != nil }).GetLogRequest()
	if req.GetStreamId() != stream.ID || req.GetSource() != "journal" || req.GetName() != "ssh.service" ||
		req.GetPriority() != "warning" || req.GetTail() != 30 || !req.GetFollow() {
		t.Fatalf("LogRequest = %v", req)
	}
	line := `{"ts":1790000000000,"unit":"ssh.service","priority":"warning","text":"Failed password"}` + "\n"
	agent.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_LogChunk{
		LogChunk: &ovpv1.LogChunk{StreamId: stream.ID, Data: []byte(line)},
	}})
	select {
	case ev := <-stream.C:
		if string(ev.Data) != line || ev.EOF {
			t.Fatalf("event = %+v", ev)
		}
	case <-ctx.Done():
		t.Fatal("journal chunk not delivered")
	}
	hub.CloseLog(stream)
	got := agent.until("LogCancel", func(m *ovpv1.HubMessage) bool { return m.GetLogCancel() != nil })
	if got.GetLogCancel().GetStreamId() != stream.ID {
		t.Fatalf("LogCancel = %v", got.GetLogCancel())
	}

	// A container stream on an agent that only offers the journal is refused.
	if _, err := hub.OpenLog(ctx, id, "web", 10, true); !errors.Is(err, ingest.ErrNoCapability) {
		t.Fatalf("OpenLog: err = %v, want ErrNoCapability", err)
	}
}
