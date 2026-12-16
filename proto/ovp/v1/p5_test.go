package ovpv1_test

import (
	"testing"

	"google.golang.org/protobuf/proto"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestLogRequestPriorityRoundTrip(t *testing.T) {
	in := &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{LogRequest: &ovpv1.LogRequest{
		StreamId: 7, Source: "journal", Name: "nginx.service", Tail: 50, Follow: true, Priority: "err",
	}}}
	raw, err := proto.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	out := &ovpv1.HubMessage{}
	if err := proto.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
	r := out.GetLogRequest()
	if r.GetStreamId() != 7 || r.GetSource() != "journal" || r.GetName() != "nginx.service" ||
		r.GetTail() != 50 || !r.GetFollow() || r.GetPriority() != "err" {
		t.Fatalf("round trip lost data: %v", r)
	}
}

// A request written by a v0.2 hub has no priority: it must decode as "".
func TestLogRequestWithoutPriority(t *testing.T) {
	raw, err := proto.Marshal(&ovpv1.LogRequest{StreamId: 1, Source: "container", Name: "web"})
	if err != nil {
		t.Fatal(err)
	}
	out := &ovpv1.LogRequest{}
	if err := proto.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
	if out.GetPriority() != "" {
		t.Fatalf("priority = %q, want empty", out.GetPriority())
	}
}
