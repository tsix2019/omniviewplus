package main

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/deep"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestSystemLogsAreOffByDefault(t *testing.T) {
	resetDeep(t)
	var sent []*ovpv1.AgentMessage
	send := func(m *ovpv1.AgentMessage) bool { sent = append(sent, m); return true }
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	ctx := context.Background()

	setupDeep(ctx, deepSettings{}, clk)
	ext := newExtension(ctx, deepSettings{}, nil, send, clk, nil) // zero value: SystemLogs false
	for _, c := range ext.Capabilities() {
		if c == "logs.journal" {
			t.Fatal("logs.journal declared although system logs are off")
		}
	}
	req := &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{
		LogRequest: &ovpv1.LogRequest{StreamId: 11, Source: "journal"},
	}}
	if !ext.HandleHub(req) {
		t.Fatal("LogRequest must be consumed")
	}
	if len(sent) != 1 {
		t.Fatalf("sent = %v", sent)
	}
	c := sent[0].GetLogChunk()
	if c.GetStreamId() != 11 || !c.GetEof() || c.GetError() != "system logs are disabled" {
		t.Fatalf("chunk = %v", c)
	}
}

func TestJournalStatusWhenOff(t *testing.T) {
	got := journalStatus(deepSettings{})
	if !strings.HasPrefix(got, "disabled") || !strings.Contains(got, "OVP_SYSTEM_LOGS=true") {
		t.Fatalf("journalStatus = %q", got)
	}
}

// Only the full Linux build carries the journal reader.
func TestJournalBackendPerBuild(t *testing.T) {
	b := journalBackend()
	full := runtime.GOOS == "linux" && !collector.Lite()
	if (b != nil) != full {
		t.Fatalf("journalBackend() = %v, want a reader only in the full Linux build", b)
	}
	got := journalStatus(deepSettings{SystemLogs: true})
	if !full && got != deep.JournalNotBuilt {
		t.Fatalf("journalStatus = %q", got)
	}
	if full && got != "available" && !strings.HasPrefix(got, "the agent user may not read the system journal") && got != "journalctl not found" {
		t.Fatalf("journalStatus = %q", got)
	}
}
