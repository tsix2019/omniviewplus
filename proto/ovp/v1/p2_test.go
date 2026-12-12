package ovpv1_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func roundTripAgent(t *testing.T, in *ovpv1.AgentMessage) *ovpv1.AgentMessage {
	t.Helper()
	b, err := proto.Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	out := &ovpv1.AgentMessage{}
	if err := proto.Unmarshal(b, out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func roundTripHub(t *testing.T, in *ovpv1.HubMessage) *ovpv1.HubMessage {
	t.Helper()
	b, err := proto.Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	out := &ovpv1.HubMessage{}
	if err := proto.Unmarshal(b, out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func TestSnapshotRoundTrip(t *testing.T) {
	out := roundTripAgent(t, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Snapshot{
		Snapshot: &ovpv1.Snapshot{Kind: "containers", Json: []byte(`{"containers":[]}`)},
	}})
	s := out.GetSnapshot()
	if s.GetKind() != "containers" || string(s.GetJson()) != `{"containers":[]}` {
		t.Fatalf("unexpected snapshot: %v", s)
	}
}

func TestLogChunkRoundTrip(t *testing.T) {
	out := roundTripAgent(t, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_LogChunk{
		LogChunk: &ovpv1.LogChunk{StreamId: 7, Data: []byte("line\n"), Eof: true, Error: "boom"},
	}})
	c := out.GetLogChunk()
	if c.GetStreamId() != 7 || string(c.GetData()) != "line\n" || !c.GetEof() || c.GetError() != "boom" {
		t.Fatalf("unexpected chunk: %v", c)
	}
}

func TestLogRequestAndCancelRoundTrip(t *testing.T) {
	out := roundTripHub(t, &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{
		LogRequest: &ovpv1.LogRequest{StreamId: 9, Source: "container", Name: "web", Tail: 100, Follow: true},
	}})
	r := out.GetLogRequest()
	if r.GetStreamId() != 9 || r.GetSource() != "container" || r.GetName() != "web" || r.GetTail() != 100 || !r.GetFollow() {
		t.Fatalf("unexpected request: %v", r)
	}
	out = roundTripHub(t, &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogCancel{
		LogCancel: &ovpv1.LogCancel{StreamId: 9},
	}})
	if out.GetLogCancel().GetStreamId() != 9 {
		t.Fatalf("unexpected cancel: %v", out.GetLogCancel())
	}
}

// A phase-1 agent never sets field 11; the hub must see an empty list.
func TestHelloCapabilitiesBackwardCompatible(t *testing.T) {
	old, err := proto.Marshal(&ovpv1.Hello{Protocol: 1, Hostname: "old-agent"})
	if err != nil {
		t.Fatal(err)
	}
	h := &ovpv1.Hello{}
	if err := proto.Unmarshal(old, h); err != nil {
		t.Fatal(err)
	}
	if len(h.GetCapabilities()) != 0 {
		t.Fatalf("want no capabilities, got %v", h.GetCapabilities())
	}
	h.Capabilities = []string{"snapshot.containers", "logs.container"}
	b, err := proto.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	h2 := &ovpv1.Hello{}
	if err := proto.Unmarshal(b, h2); err != nil {
		t.Fatal(err)
	}
	if len(h2.GetCapabilities()) != 2 || h2.GetCapabilities()[1] != "logs.container" {
		t.Fatalf("capabilities lost: %v", h2.GetCapabilities())
	}
}

func TestUpgradeSumsRoundTrip(t *testing.T) {
	in := &ovpv1.HubMessage{Body: &ovpv1.HubMessage_Upgrade{Upgrade: &ovpv1.Upgrade{
		Version: "1.2.3", Url: "/dl/x", Sha256: "ab", Size: 7,
		Sums: []byte("aa  ovp-agent_1.2.3_linux_amd64\n"), SumsSig: []byte("sig\n"),
	}}}
	got := roundTripHub(t, in).GetUpgrade()
	if string(got.GetSums()) != "aa  ovp-agent_1.2.3_linux_amd64\n" || string(got.GetSumsSig()) != "sig\n" {
		t.Fatalf("got %+v", got)
	}
}

// An Upgrade from a hub that predates fields 5 and 6 decodes with empty sums.
func TestUpgradeWithoutSumsBackwardCompatible(t *testing.T) {
	var old []byte
	old = protowire.AppendTag(old, 1, protowire.BytesType)
	old = protowire.AppendString(old, "1.2.3")
	old = protowire.AppendTag(old, 2, protowire.BytesType)
	old = protowire.AppendString(old, "/dl/ovp-agent_1.2.3_linux_amd64")
	old = protowire.AppendTag(old, 3, protowire.BytesType)
	old = protowire.AppendString(old, strings.Repeat("a", 64))
	old = protowire.AppendTag(old, 4, protowire.VarintType)
	old = protowire.AppendVarint(old, 42)
	u := &ovpv1.Upgrade{}
	if err := proto.Unmarshal(old, u); err != nil {
		t.Fatal(err)
	}
	if u.GetVersion() != "1.2.3" || u.GetSize() != 42 || len(u.GetSums()) != 0 || len(u.GetSumsSig()) != 0 {
		t.Fatalf("got %+v", u)
	}
}
