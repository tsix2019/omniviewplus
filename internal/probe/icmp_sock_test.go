//go:build !windows

package probe

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// Where this process may not open ICMP sockets (no CAP_NET_RAW and a group
// outside net.ipv4.ping_group_range on Linux), a ping fails with the reason
// and the probe reports it; nothing panics.
func TestSockPingerWithoutPermission(t *testing.T) {
	if p := NewPinger(); p != nil {
		t.Skipf("this process may open ICMP sockets (%s)", p.(*sockPinger).v4)
	}
	p := &sockPinger{v4: "udp4"}
	_, _, err := p.Ping(context.Background(), net.ParseIP("127.0.0.1"), 1, 100*time.Millisecond)
	if !errors.Is(err, errICMPNotPermitted) {
		t.Fatalf("Ping() error = %v, want errICMPNotPermitted", err)
	}
	r := newTestRunner(loopbackOnly)
	r.Pinger = p
	res := r.Run(context.Background(), icmpSpec("127.0.0.1", 1))
	if res.OK || res.HasValue || !strings.HasPrefix(res.Detail, "icmp: unprivileged ICMP is not permitted") {
		t.Fatalf("Run() = %+v, want a failure naming the reason", res)
	}
	t.Logf("detail: %s", res.Detail)
}

func TestSockPingerWithoutAddressFamily(t *testing.T) {
	p := &sockPinger{v4: "udp4"}
	_, _, err := p.Ping(context.Background(), net.ParseIP("::1"), 1, 100*time.Millisecond)
	if err == nil || err.Error() != "IPv6 echo is not available on this host" {
		t.Fatalf("Ping(::1) error = %v", err)
	}
}
