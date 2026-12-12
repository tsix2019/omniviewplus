package transport

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestWSURL(t *testing.T) {
	ok := map[string]string{
		"https://mon.example.com":      "wss://mon.example.com/ws/agent",
		"https://mon.example.com/":     "wss://mon.example.com/ws/agent",
		"http://127.0.0.1:4399":        "ws://127.0.0.1:4399/ws/agent",
		"https://example.com/ovp/?x=1": "wss://example.com/ovp/ws/agent",
		// Never dialled (config.Validate rejects user info), but dial errors
		// print this URL, so it must not carry a secret either.
		"https://u:p@example.com/#f": "wss://example.com/ws/agent",
	}
	for in, want := range ok {
		if got, err := WSURL(in); err != nil || got != want {
			t.Errorf("WSURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "mon.example.com", "ftp://mon.example.com", "https://"} {
		if _, err := WSURL(in); err == nil {
			t.Errorf("WSURL(%q) should fail", in)
		}
	}
}

func TestQueue(t *testing.T) {
	at := func(i int) time.Time { return time.Unix(int64(i), 0) }
	var q queue
	q.setLimit(3)
	for i := 1; i <= 5; i++ {
		q.push(item{at: at(i)})
	}
	if q.len() != 3 || !q.peek().at.Equal(at(3)) {
		t.Fatalf("after overflow: len=%d oldest=%v, want 3 and item 3", q.len(), q.peek().at)
	}
	q.pop()
	if q.len() != 2 || !q.peek().at.Equal(at(4)) {
		t.Errorf("after pop: len=%d oldest=%v", q.len(), q.peek().at)
	}
	q.push(item{at: at(6)})
	q.setLimit(1)
	if q.len() != 1 || !q.peek().at.Equal(at(6)) {
		t.Errorf("after shrinking: len=%d oldest=%v, want the newest item only", q.len(), q.peek().at)
	}
}

func TestQueueCap(t *testing.T) {
	cases := map[time.Duration]int{
		30 * time.Second: 120, 5 * time.Second: 120, 2 * time.Second: 300,
		time.Second: 600, 0: 600, 300 * time.Second: 120,
	}
	for interval, want := range cases {
		if got := queueCap(interval); got != want {
			t.Errorf("queueCap(%v) = %d, want %d", interval, got, want)
		}
	}
}

func TestBackoff(t *testing.T) {
	b := backoff{rnd: func() float64 { return 0.5 }} // 0.5 means no jitter
	want := []time.Duration{1, 2, 4, 8, 16, 32, 60, 60, 60}
	for i, w := range want {
		if got := b.next(); got != w*time.Second {
			t.Errorf("attempt %d: %v, want %v", i+1, got, w*time.Second)
		}
	}
	b.reset()
	if got := b.next(); got != time.Second {
		t.Errorf("after reset: %v, want 1s", got)
	}

	low := backoff{rnd: func() float64 { return 0 }}
	if got := low.next(); got != 800*time.Millisecond {
		t.Errorf("minimum jitter: %v, want 800ms", got)
	}
	high := backoff{rnd: func() float64 { return 0.999999 }}
	if got := high.next(); got <= 1100*time.Millisecond || got > 1200*time.Millisecond {
		t.Errorf("maximum jitter: %v, want just under 1.2s", got)
	}
}

func TestFrameReport(t *testing.T) {
	at := time.UnixMilli(1_800_000_000_123)
	samples := []*ovpv1.Sample{
		{Metric: "cpu.usage", Value: 12.5},
		{Metric: "disk.usage", Label: "/", Value: 40},
	}
	probes := []*ovpv1.ProbeResult{{ProbeId: 7, CheckedAtMs: 1_800_000_000_000, Ok: false, LatencyMs: 3, Detail: "status 500"}}
	body, err := encodeReportBody(at, samples, probes)
	if err != nil {
		t.Fatal(err)
	}

	for _, age := range []uint32{0, 1234, 3_599_999} {
		var msg ovpv1.AgentMessage
		if err := proto.Unmarshal(frameReport(body, age), &msg); err != nil {
			t.Fatalf("age %d: frame does not decode: %v", age, err)
		}
		r := msg.GetReport()
		if r == nil {
			t.Fatalf("age %d: frame is not a Report: %v", age, &msg)
		}
		if r.CollectedAtMs != at.UnixMilli() || r.AgeMs != age {
			t.Errorf("age %d: collected_at=%d age=%d", age, r.CollectedAtMs, r.AgeMs)
		}
		if len(r.Samples) != 2 || !proto.Equal(r.Samples[1], samples[1]) {
			t.Errorf("age %d: samples = %v", age, r.Samples)
		}
		if len(r.ProbeResults) != 1 || !proto.Equal(r.ProbeResults[0], probes[0]) {
			t.Errorf("age %d: probe results = %v", age, r.ProbeResults)
		}
	}
}

func TestEncodeReportBodyEnforcesLimits(t *testing.T) {
	samples := make([]*ovpv1.Sample, 4001)
	for i := range samples {
		samples[i] = &ovpv1.Sample{Metric: "m", Value: float64(i)}
	}
	probes := make([]*ovpv1.ProbeResult, 501)
	for i := range probes {
		probes[i] = &ovpv1.ProbeResult{ProbeId: int64(i)}
	}
	body, err := encodeReportBody(time.Unix(0, 0), samples, probes)
	if err != nil {
		t.Fatal(err)
	}
	var r ovpv1.Report
	if err := proto.Unmarshal(body, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Samples) != 4000 || len(r.ProbeResults) != 500 || r.ProbeResults[0].ProbeId != 1 {
		t.Errorf("samples=%d probes=%d first probe=%d; want 4000, 500 and the newest probe results kept",
			len(r.Samples), len(r.ProbeResults), r.ProbeResults[0].ProbeId)
	}
}
