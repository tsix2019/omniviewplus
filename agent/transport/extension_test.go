package transport

import (
	"context"
	"testing"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestExtensionHooksAndSend(t *testing.T) {
	connected := make(chan struct{}, 4)
	disconnected := make(chan struct{}, 4)
	handled := make(chan *ovpv1.HubMessage, 4)
	h := newHarness(t, func(h *harness, o *Options) {
		o.Hello.Capabilities = []string{"snapshot.containers"}
		o.OnConnected = func() { connected <- struct{}{} }
		o.OnDisconnected = func() { disconnected <- struct{}{} }
		o.HandleHub = func(m *ovpv1.HubMessage) bool {
			if m.GetLogRequest() == nil {
				return false
			}
			handled <- m
			return true
		}
	})
	if h.c.Send(&ovpv1.AgentMessage{}) {
		t.Fatal("Send before Welcome must report false")
	}

	hc := h.hub.accept()
	hello := recv(t, hc.hellos, "Hello")
	if got := hello.GetCapabilities(); len(got) != 1 || got[0] != "snapshot.containers" {
		t.Fatalf("Hello.Capabilities = %v, want [snapshot.containers]", got)
	}
	hc.welcome("")
	recv(t, connected, "OnConnected")

	hc.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{
		LogRequest: &ovpv1.LogRequest{StreamId: 3, Source: "container", Name: "web"},
	}})
	if m := recv(t, handled, "HandleHub"); m.GetLogRequest().GetStreamId() != 3 {
		t.Fatalf("HandleHub got %v", m)
	}

	sent := &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{Json: []byte(`{"hw":2}`)}}}
	if !h.c.Send(sent) {
		t.Fatal("Send after Welcome must report true")
	}
	// The Welcome also triggers the regular hardware inventory ({"hw":1}).
	for i := 0; ; i++ {
		hw := recv(t, hc.hardware, "the message passed to Send")
		if string(hw.GetJson()) == `{"hw":2}` {
			break
		}
		if i == 2 {
			t.Fatal("the message passed to Send never arrived")
		}
	}

	hc.drop()
	recv(t, disconnected, "OnDisconnected")
	if h.c.Send(sent) {
		t.Fatal("Send after a disconnect must report false")
	}
}

// Send never blocks: with the loop's event queue full, or after Run has
// returned, it reports false at once.
func TestSendNeverBlocks(t *testing.T) {
	c, err := New(Options{
		HubURL:  "http://127.0.0.1:1",
		Token:   "ovp_dev_test",
		Hello:   &ovpv1.Hello{},
		Collect: func(context.Context) []*ovpv1.Sample { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	c.online.Store(true) // as if welcomed; no loop drains the queue
	m := &ovpv1.AgentMessage{}
	for i := range cap(c.events) {
		if !c.Send(m) {
			t.Fatalf("Send %d reported false with room in the queue", i)
		}
	}
	if c.Send(m) {
		t.Fatal("Send on a full queue must report false")
	}
	<-c.events // room again, but Run has returned:
	close(c.done)
	for range 100 {
		if c.Send(m) {
			t.Fatal("Send after Run returned must report false")
		}
	}
}
