package validate

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestCapabilities(t *testing.T) {
	in := []string{"logs.container", "Bad Cap", "snapshot.smart", "logs.container", "", "probe.http_json", "x\x00y"}
	got := Capabilities(in)
	want := []string{"logs.container", "snapshot.smart", "probe.http_json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := Capabilities(nil); got == nil || len(got) != 0 {
		t.Fatalf("Capabilities(nil) = %#v, want empty non-nil slice", got)
	}
	many := make([]string, 0, 100)
	for i := 0; i < 100; i++ {
		many = append(many, "cap."+strings.Repeat("a", i+1)[:1]+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	if got := Capabilities(many); len(got) != MaxCapabilities {
		t.Fatalf("len = %d, want %d", len(got), MaxCapabilities)
	}
}

func TestSnapshotKindAndContainerName(t *testing.T) {
	for _, k := range []string{"containers", "smart", "pools", "services"} {
		if !SnapshotKind(k) {
			t.Errorf("SnapshotKind(%q) = false", k)
		}
	}
	for _, k := range []string{"", "hardware", "netinfo", "Containers"} {
		if SnapshotKind(k) {
			t.Errorf("SnapshotKind(%q) = true", k)
		}
	}
	for _, n := range []string{"web", "my-app_1", "a.b", "0db"} {
		if !ContainerName(n) {
			t.Errorf("ContainerName(%q) = false", n)
		}
	}
	for _, n := range []string{"", "/web", "a/b", "../x", "-web", "a b", "a?b", strings.Repeat("a", 129)} {
		if ContainerName(n) {
			t.Errorf("ContainerName(%q) = true", n)
		}
	}
}

func TestSnapshot(t *testing.T) {
	ok := &ovpv1.Snapshot{Kind: "smart", Json: []byte(`{"disks":[]}`)}
	if err := Snapshot(ok); err != nil {
		t.Fatalf("valid snapshot rejected: %v", err)
	}
	bad := []*ovpv1.Snapshot{
		nil,
		{Kind: "hardware", Json: []byte(`{}`)},
		{Kind: "smart", Json: nil},
		{Kind: "smart", Json: []byte(`{"disks":`)},
		{Kind: "smart", Json: []byte(`[1,2]`)},
		{Kind: "smart", Json: append([]byte(`{"a":"`), append(bytes.Repeat([]byte("x"), MaxSnapshotBytes), []byte(`"}`)...)...)},
	}
	for i, s := range bad {
		if err := Snapshot(s); err == nil {
			t.Errorf("case %d: invalid snapshot accepted", i)
		}
	}
}

func TestLogChunk(t *testing.T) {
	c := &ovpv1.LogChunk{StreamId: 1, Data: []byte("x"), Error: "bad\x00thing" + strings.Repeat("e", 400)}
	if err := LogChunk(c); err != nil {
		t.Fatalf("valid chunk rejected: %v", err)
	}
	if strings.ContainsRune(c.Error, 0) || len(c.Error) > 256 {
		t.Fatalf("error not cleaned: %q", c.Error)
	}
	if err := LogChunk(nil); err == nil {
		t.Error("nil chunk accepted")
	}
	if err := LogChunk(&ovpv1.LogChunk{StreamId: 0, Data: []byte("x")}); err == nil {
		t.Error("stream id 0 accepted")
	}
	big := &ovpv1.LogChunk{StreamId: 1, Data: bytes.Repeat([]byte("x"), MaxLogChunkBytes+1)}
	if err := LogChunk(big); err == nil {
		t.Error("oversized chunk accepted")
	}
}

func TestLogRequest(t *testing.T) {
	r := &ovpv1.LogRequest{StreamId: 3, Source: "container", Name: "web", Tail: 5000, Follow: true}
	if err := LogRequest(r); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	if r.Tail != MaxLogTail {
		t.Fatalf("tail = %d, want %d", r.Tail, MaxLogTail)
	}
	bad := []*ovpv1.LogRequest{
		nil,
		{StreamId: 0, Source: "container", Name: "web"},
		{StreamId: 1, Source: "journal", Name: "web"},
		{StreamId: 1, Source: "container", Name: "../etc"},
	}
	for i, r := range bad {
		if err := LogRequest(r); err == nil {
			t.Errorf("case %d: invalid request accepted", i)
		}
	}
}

func TestHelloCleansCapabilities(t *testing.T) {
	h := &ovpv1.Hello{
		Protocol: 1, AgentVersion: "0.2.0", InstallType: "binary", Hostname: "box",
		Os: "linux", Arch: "amd64", Platform: "ubuntu 24.04", Kernel: "6.8.0",
		Capabilities: []string{"logs.container", "NOT VALID", "logs.container"},
	}
	if err := Hello(h); err != nil {
		t.Fatalf("Hello: %v", err)
	}
	if !reflect.DeepEqual(h.Capabilities, []string{"logs.container"}) {
		t.Fatalf("capabilities = %v", h.Capabilities)
	}
}

func TestSnapshotRejectsUnicodeWhitespace(t *testing.T) {
	for _, tail := range []string{"\u00a0", "\u2003", "\x00"} {
		if err := Snapshot(&ovpv1.Snapshot{Kind: "smart", Json: []byte(`{"a":1}` + tail)}); err == nil {
			t.Errorf("trailing %q accepted", tail)
		}
		if err := Snapshot(&ovpv1.Snapshot{Kind: "smart", Json: []byte(tail + `{"a":1}`)}); err == nil {
			t.Errorf("leading %q accepted", tail)
		}
	}
	if err := Snapshot(&ovpv1.Snapshot{Kind: "smart", Json: []byte(" \r\n\t{\"a\":1}\n")}); err != nil {
		t.Errorf("JSON whitespace rejected: %v", err)
	}
}

func TestSizeAndRangeBoundaries(t *testing.T) {
	pad := func(n int) []byte { // a valid object of exactly n bytes
		b := []byte(`{"a":"` + strings.Repeat("x", n-8) + `"}`)
		if len(b) != n {
			t.Fatalf("helper built %d bytes, want %d", len(b), n)
		}
		return b
	}
	if err := Snapshot(&ovpv1.Snapshot{Kind: "smart", Json: pad(MaxSnapshotBytes)}); err != nil {
		t.Errorf("snapshot of exactly the limit rejected: %v", err)
	}
	if err := Snapshot(&ovpv1.Snapshot{Kind: "smart", Json: pad(MaxSnapshotBytes + 1)}); err == nil {
		t.Error("snapshot one byte over the limit accepted")
	}
	if err := LogChunk(&ovpv1.LogChunk{StreamId: 1, Data: bytes.Repeat([]byte("x"), MaxLogChunkBytes)}); err != nil {
		t.Errorf("chunk of exactly the limit rejected: %v", err)
	}
	for _, tail := range []uint32{0, 1, MaxLogTail, MaxLogTail + 1} {
		r := &ovpv1.LogRequest{StreamId: 1, Source: LogSourceContainer, Name: "web", Tail: tail}
		if err := LogRequest(r); err != nil {
			t.Fatalf("tail %d rejected: %v", tail, err)
		}
		if want := min(tail, MaxLogTail); r.Tail != want {
			t.Errorf("tail %d clamped to %d, want %d", tail, r.Tail, want)
		}
	}
	for _, n := range []string{"a\n", "a\r", "%2e", "a%2fb", "a\x00", "é"} {
		if ContainerName(n) {
			t.Errorf("ContainerName(%q) = true", n)
		}
	}
}
