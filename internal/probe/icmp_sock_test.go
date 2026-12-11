//go:build !windows

package probe

import (
	"context"
	"errors"
	"net"
	"os"
	"runtime"
	"strings"
	"syscall"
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

func TestSendErrorDropsAddresses(t *testing.T) {
	err := &net.OpError{Op: "write", Net: "ip4", Addr: &net.IPAddr{IP: net.ParseIP("192.0.2.1")},
		Err: os.NewSyscallError("sendto", syscall.ENETUNREACH)}
	if got := sendError(err).Error(); got != "sendto: network is unreachable" {
		t.Errorf("sendError() = %q", got)
	}
	if got := sendError(errors.New("x")).Error(); got != "x" {
		t.Errorf("sendError(plain) = %q", got)
	}
}

// A real send failure: Linux refuses echo requests to the broadcast address
// on a socket without SO_BROADCAST. Nothing is received, and the cause is
// reported instead of a bare timeout.
func TestSockPingerReportsSendFailure(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("relies on Linux refusing broadcast without SO_BROADCAST")
	}
	p := NewPinger()
	if p == nil {
		t.Skip("ICMP is not available to this process")
	}
	_, _, err := p.Ping(context.Background(), net.ParseIP("255.255.255.255"), 1, 100*time.Millisecond)
	var lost *lostError
	if !errors.As(err, &lost) || !strings.HasPrefix(lost.Error(), "sendto: ") {
		t.Fatalf("Ping(broadcast) error = %v, want a lostError naming the send failure", err)
	}
	t.Logf("cause: %v", lost)
}
