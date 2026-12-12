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

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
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

// echoConn answers every echo request it is sent. First it delivers a reply
// with a foreign payload, as a raw endpoint sees for other processes' pings,
// then the matching reply. failWrites makes every send fail; foreignOnly
// leaves out the matching reply.
type echoConn struct {
	net.PacketConn // nil: only the methods below are used
	v6             bool
	failWrites     bool
	foreignOnly    bool
	queue          [][]byte
	sent           int
}

func (c *echoConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	c.sent++
	if c.failWrites {
		return 0, &net.OpError{Op: "write", Net: "ip4", Err: os.NewSyscallError("sendto", syscall.ENETUNREACH)}
	}
	proto, reply := protoICMPv4, icmp.Type(ipv4.ICMPTypeEchoReply)
	if c.v6 {
		proto, reply = protoICMPv6, ipv6.ICMPTypeEchoReply
	}
	m, err := icmp.ParseMessage(proto, b)
	if err != nil {
		return 0, err
	}
	req := m.Body.(*icmp.Echo)
	replies := [][]byte{[]byte("someone else"), req.Data}
	if c.foreignOnly {
		replies = replies[:1]
	}
	for _, data := range replies {
		wb, err := (&icmp.Message{Type: reply, Body: &icmp.Echo{ID: req.ID, Seq: req.Seq, Data: data}}).Marshal(nil)
		if err != nil {
			return 0, err
		}
		c.queue = append(c.queue, wb)
	}
	return len(b), nil
}

func (c *echoConn) ReadFrom(b []byte) (int, net.Addr, error) {
	if len(c.queue) == 0 {
		return 0, nil, os.ErrDeadlineExceeded
	}
	n := copy(b, c.queue[0])
	c.queue = c.queue[1:]
	return n, &net.IPAddr{}, nil
}

func (c *echoConn) SetReadDeadline(time.Time) error { return nil }

func TestEchoMatchesRepliesOnPayload(t *testing.T) {
	for _, v6 := range []bool{false, true} {
		c := &echoConn{v6: v6}
		got, avg, err := Echo(context.Background(), c, &net.IPAddr{}, v6, 3, time.Second)
		if err != nil || got != 3 || avg < 0 || c.sent != 3 {
			t.Fatalf("v6=%v: Echo() = %d, %v, %v after %d sends; want 3 replies", v6, got, avg, err, c.sent)
		}
		// Each matching reply was read for its own request. Without the
		// payload check the foreign reply would be counted instead, and the
		// matching ones would pile up unread.
		if len(c.queue) != 0 {
			t.Fatalf("v6=%v: %d replies left unread", v6, len(c.queue))
		}
		// Replies with the right ID and sequence but a foreign payload are
		// not ours.
		c = &echoConn{v6: v6, foreignOnly: true}
		got, avg, err = Echo(context.Background(), c, &net.IPAddr{}, v6, 2, time.Second)
		if err != nil || got != 0 || avg != 0 || c.sent != 2 {
			t.Fatalf("v6=%v: Echo() with foreign replies only = %d, %v, %v; want 0, 0, nil", v6, got, avg, err)
		}
	}
}

func TestEchoCountsFailedSendsAsLost(t *testing.T) {
	c := &echoConn{failWrites: true}
	got, _, err := Echo(context.Background(), c, &net.IPAddr{}, false, 2, time.Second)
	if got != 0 || c.sent != 2 || !IsLost(err) || err.Error() != "sendto: network is unreachable" {
		t.Fatalf("Echo() = %d, %v after %d sends; want 0 and a lost error", got, err, c.sent)
	}
	if IsLost(errors.New("bind: permission denied")) || IsLost(nil) {
		t.Fatal("IsLost accepted an error that is not a lost echo")
	}
}
