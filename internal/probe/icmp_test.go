package probe

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type fakePinger struct {
	received int
	avg      time.Duration
	err      error

	gotIP    net.IP
	gotCount int
	gotPer   time.Duration
}

func (f *fakePinger) Ping(ctx context.Context, ip net.IP, count int, per time.Duration) (int, time.Duration, error) {
	f.gotIP, f.gotCount, f.gotPer = ip, count, per
	return f.received, f.avg, f.err
}

func icmpSpec(target string, count uint32) *ovpv1.ProbeSpec {
	return &ovpv1.ProbeSpec{Id: 1, Kind: "icmp", Target: target, IntervalSec: 60, TimeoutSec: 4, Count: count}
}

func TestICMPProbe(t *testing.T) {
	tests := []struct {
		name      string
		pinger    *fakePinger
		count     uint32
		wantCount int
		ok        bool
		value     float64
		latency   uint32
		detail    string
	}{
		{"all replies", &fakePinger{received: 4, avg: 12 * time.Millisecond}, 0, 4, true, 0, 12, ""},
		{"half lost", &fakePinger{received: 2, avg: 30 * time.Millisecond}, 4, 4, true, 50, 30, ""},
		{"one of ten", &fakePinger{received: 1, avg: time.Millisecond}, 10, 10, true, 90, 1, ""},
		{"count is capped", &fakePinger{received: 10}, 50, 10, true, 0, 0, ""},
		{"all lost", &fakePinger{}, 4, 4, false, 100, 0, "icmp: 100% packet loss"},
		{"socket error", &fakePinger{err: errors.New("operation not permitted")}, 4, 4, false, 0, 0, "icmp: operation not permitted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newTestRunner(loopbackOnly)
			r.Pinger = tt.pinger
			res := r.Run(context.Background(), icmpSpec("127.0.0.1", tt.count))
			if res.OK != tt.ok || res.Value != tt.value || res.LatencyMS != tt.latency || res.Detail != tt.detail {
				t.Fatalf("Run() = %+v, want ok=%v value=%v latency=%v detail=%q", res, tt.ok, tt.value, tt.latency, tt.detail)
			}
			if res.HasValue != (tt.pinger.err == nil) {
				t.Errorf("HasValue = %v", res.HasValue)
			}
			if tt.pinger.gotCount != tt.wantCount || !tt.pinger.gotIP.Equal(net.ParseIP("127.0.0.1")) {
				t.Errorf("Ping called with ip=%v count=%d", tt.pinger.gotIP, tt.pinger.gotCount)
			}
			if tt.pinger.gotPer <= 0 || tt.pinger.gotPer > 2*time.Second {
				t.Errorf("per-echo wait = %v, want within (0, 2s]", tt.pinger.gotPer)
			}
		})
	}
}

func TestICMPProbeResolvesAndChecksAllowlist(t *testing.T) {
	p := &fakePinger{received: 4}
	r := newTestRunner(loopbackOnly)
	r.Pinger = p
	r.Resolver = staticResolver{"203.0.113.7", "127.0.0.9"}
	res := r.Run(context.Background(), icmpSpec("gw.test", 4))
	if !res.OK || !p.gotIP.Equal(net.ParseIP("127.0.0.9")) {
		t.Fatalf("Run() = %+v, pinged %v; want the allowed address 127.0.0.9", res, p.gotIP)
	}

	blocked := newTestRunner(denyEverything)
	bp := &fakePinger{received: 4}
	blocked.Pinger = bp
	res = blocked.Run(context.Background(), icmpSpec("127.0.0.1", 4))
	if res.OK || res.HasValue || res.Detail != "blocked by agent allowlist" {
		t.Fatalf("blocked: %+v", res)
	}
	if bp.gotIP != nil {
		t.Errorf("a blocked target was pinged: %v", bp.gotIP)
	}
}

func TestICMPProbeWithoutPinger(t *testing.T) {
	res := newTestRunner(loopbackOnly).Run(context.Background(), icmpSpec("127.0.0.1", 4))
	if res.OK || res.Detail != "icmp: not available on this host" {
		t.Fatalf("Run() = %+v", res)
	}
}

// Exercises the real sockets (or IcmpSendEcho on Windows). Skipped where the
// process is not allowed to send ICMP, which is exactly the case in which the
// agent does not declare the probe.icmp capability.
func TestRealPingLoopback(t *testing.T) {
	p := NewPinger()
	if p == nil {
		t.Skip("ICMP is not available to this process")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	received, avg, err := p.Ping(ctx, net.ParseIP("127.0.0.1"), 2, time.Second)
	if err != nil || received != 2 {
		t.Fatalf("Ping(127.0.0.1) = %d, %v, %v; want 2 replies", received, avg, err)
	}
	t.Logf("pinger %T: 2 replies, avg %v", p, avg)
}
