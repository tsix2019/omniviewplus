package ingest

import (
	"errors"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestOpenRequestSendsJournalRequest(t *testing.T) {
	b, link, _ := newP2Broker()
	in := &ovpv1.LogRequest{Source: "journal", Name: "nginx.service", Priority: "err", Tail: 20, Follow: true}
	s, err := b.openRequest(7, in)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close(s)
	if in.StreamId != 0 {
		t.Fatal("openRequest must not modify the caller's request")
	}
	reqs := link.requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %v", reqs)
	}
	r := reqs[0]
	if r.GetStreamId() != s.ID || r.GetSource() != "journal" || r.GetName() != "nginx.service" ||
		r.GetPriority() != "err" || r.GetTail() != 20 || !r.GetFollow() {
		t.Fatalf("LogRequest = %v (stream %d)", r, s.ID)
	}
	if r == in {
		t.Fatal("openRequest must send a copy, not the caller's request")
	}

	b.chunk(7, &ovpv1.LogChunk{StreamId: s.ID, Data: []byte(`{"ts":1,"unit":"nginx.service","priority":"err","text":"x"}` + "\n")})
	ev, ok := p2Recv(t, s)
	if !ok || ev.EOF || len(ev.Data) == 0 {
		t.Fatalf("event = %+v ok=%v", ev, ok)
	}
}

func TestOpenStillSendsContainerRequests(t *testing.T) {
	b, link, _ := newP2Broker()
	s, err := b.open(7, "web", 50, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close(s)
	r := link.requests()[0]
	if r.GetSource() != "container" || r.GetName() != "web" || r.GetPriority() != "" || r.GetTail() != 50 || r.GetFollow() {
		t.Fatalf("LogRequest = %v", r)
	}
}

// Container and journal streams count against the same per-agent limit.
func TestJournalAndContainerStreamsShareTheLimit(t *testing.T) {
	b, _, _ := newP2Broker()
	for i := 0; i < MaxLogStreamsPerAgent; i++ {
		var err error
		if i%2 == 0 {
			_, err = b.open(7, "web", 0, true)
		} else {
			_, err = b.openRequest(7, &ovpv1.LogRequest{Source: "journal"})
		}
		if err != nil {
			t.Fatalf("stream %d: %v", i, err)
		}
	}
	if _, err := b.openRequest(7, &ovpv1.LogRequest{Source: "journal"}); !errors.Is(err, ErrTooManyStreams) {
		t.Fatalf("journal stream over the limit: err = %v", err)
	}
	if _, err := b.open(7, "web", 0, true); !errors.Is(err, ErrTooManyStreams) {
		t.Fatalf("container stream over the limit: err = %v", err)
	}
	// Another device is not affected.
	if _, err := b.openRequest(8, &ovpv1.LogRequest{Source: "journal"}); err != nil {
		t.Fatalf("other device: %v", err)
	}
}

func TestOpenRequestOffline(t *testing.T) {
	b, link, _ := newP2Broker()
	link.setOffline(7)
	if _, err := b.openRequest(7, &ovpv1.LogRequest{Source: "journal"}); !errors.Is(err, ErrAgentOffline) {
		t.Fatalf("err = %v, want ErrAgentOffline", err)
	}
	if n := len(link.requests()); n != 0 {
		t.Fatalf("%d requests sent to an offline agent", n)
	}
}

// Preflight A7: the shutdown check of the container path also covers
// journal streams.
func TestOpenRequestAfterShutdown(t *testing.T) {
	b, link, _ := newP2Broker()
	b.shutdown("hub shutting down")
	if _, err := b.openRequest(7, &ovpv1.LogRequest{Source: "journal"}); !errors.Is(err, ErrAgentOffline) {
		t.Fatalf("err = %v, want ErrAgentOffline", err)
	}
	if n := len(link.requests()); n != 0 {
		t.Fatalf("%d requests sent after shutdown", n)
	}
}

// Preflight A7: a journal stream that ends while its LogRequest is on the
// way is cancelled, like a container stream.
func TestOpenRequestCancelsStreamEndedDuringOpen(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	link := &p2Link{offline: map[int64]bool{}}
	var b *logBroker
	send := func(id int64, m *ovpv1.HubMessage) bool {
		if m.GetLogRequest() != nil {
			b.dropDevice(id, "agent reconnected", false)
		}
		return link.send(id, m)
	}
	b = newLogBroker(clk, send, link.online)
	s, err := b.openRequest(7, &ovpv1.LogRequest{Source: "journal", Follow: true})
	if err != nil {
		t.Fatal(err)
	}
	ev, ok := p2Recv(t, s)
	if !ok || !ev.EOF || ev.Err != "agent reconnected" {
		t.Fatalf("event = %+v ok=%v", ev, ok)
	}
	if got := link.cancels(); len(got) != 1 || got[0] != s.ID {
		t.Fatalf("cancels = %v, want [%d]", got, s.ID)
	}
}
