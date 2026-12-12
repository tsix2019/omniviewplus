//go:build linux

package wanping

import (
	"context"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

// newDevicePinger skips the test where this process may open no ICMP socket
// bound to a device: neither the datagram endpoint (ping_group_range, Linux
// 5.7 or later) nor a raw socket (CAP_NET_RAW) is available.
func newDevicePinger(t *testing.T) *devicePinger {
	t.Helper()
	p := NewDevicePinger()
	if p == nil {
		t.Skip("no ICMP socket can be bound to a device here; run as root or widen net.ipv4.ping_group_range")
	}
	dp := p.(*devicePinger)
	t.Logf("IPv4 socket: %s, IPv6 socket: %s", dp.v4, dp.v6)
	return dp
}

func TestDevicePingerLoopback(t *testing.T) {
	p := newDevicePinger(t)
	if p.v4 == noSocket {
		t.Skip("no IPv4 ICMP socket")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got, _, err := p.Ping(ctx, "lo", netip.MustParseAddr("127.0.0.1"), 2, time.Second)
	if err != nil || got != 2 {
		t.Fatalf("Ping over lo = %d, %v; want 2 replies", got, err)
	}
	if _, _, err := p.Ping(ctx, "ovpnosuchdev0", netip.MustParseAddr("127.0.0.1"), 1, time.Second); err == nil {
		t.Fatal("binding to a missing device must fail")
	}
}

// Bound to lo, an echo request to an address that is not on lo gets no reply
// (or cannot be sent at all): that is loss, not an error.
func TestDevicePingerUnreachableIsLoss(t *testing.T) {
	p := newDevicePinger(t)
	if p.v4 == noSocket {
		t.Skip("no IPv4 ICMP socket")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got, avg, err := p.Ping(ctx, "lo", netip.MustParseAddr("192.0.2.1"), 1, 200*time.Millisecond)
	if err != nil || got != 0 || avg != 0 {
		t.Fatalf("Ping(192.0.2.1) over lo = %d, %v, %v; want 0, 0, nil", got, avg, err)
	}
}

// The socket really leaves through the bound device: bound to a device other
// than lo, the kernel refuses to send to 127.0.0.1, so the echo that worked
// over lo is now lost.
func TestDevicePingerHonoursTheDevice(t *testing.T) {
	p := newDevicePinger(t)
	if p.v4 == noSocket {
		t.Skip("no IPv4 ICMP socket")
	}
	dev := otherUpDevice()
	if dev == "" {
		t.Skip("no network device other than lo is up")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got, _, err := p.Ping(ctx, dev, netip.MustParseAddr("127.0.0.1"), 1, 200*time.Millisecond)
	if err != nil || got != 0 {
		t.Fatalf("Ping(127.0.0.1) bound to %s = %d, %v; want 0 replies and no error", dev, got, err)
	}
}

func TestDevicePingerLoopbackIPv6(t *testing.T) {
	p := newDevicePinger(t)
	if p.v6 == noSocket {
		t.Skip("no IPv6 ICMP socket")
	}
	if !loHas(netip.IPv6Loopback()) {
		t.Skip("::1 is not configured on lo")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got, _, err := p.Ping(ctx, "lo", netip.IPv6Loopback(), 2, time.Second)
	if err != nil || got != 2 {
		t.Fatalf("Ping ::1 over lo = %d, %v; want 2 replies", got, err)
	}
}

func TestDevicePingerWithoutAddressFamily(t *testing.T) {
	p := &devicePinger{v4: dgramSocket}
	_, _, err := p.Ping(context.Background(), "lo", netip.IPv6Loopback(), 1, time.Second)
	if err == nil || err.Error() != "IPv6 echo is not available on this host" {
		t.Fatalf("Ping(::1) error = %v", err)
	}
}

func loHas(want netip.Addr) bool {
	lo, err := net.InterfaceByName("lo")
	if err != nil {
		return false
	}
	addrs, err := lo.Addrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok && ip.Unmap() == want {
				return true
			}
		}
	}
	return false
}

// otherUpDevice returns a device other than lo whose link is really up: an
// administratively up bridge without carrier (docker0 on a CI runner) has
// operstate "down" and is skipped.
func otherUpDevice() string {
	ifs, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		b, err := os.ReadFile("/sys/class/net/" + i.Name + "/operstate")
		if err == nil && strings.TrimSpace(string(b)) == "up" {
			return i.Name
		}
	}
	return ""
}

func TestDevicePingerRejectsBadDeviceNames(t *testing.T) {
	p := &devicePinger{v4: dgramSocket, v6: dgramSocket}
	for _, dev := range []string{"", ".", "..", "eth0:1", "a/b", "br lan", "x\x00", "sixteen-bytes-xx"} {
		_, _, err := p.Ping(context.Background(), dev, netip.MustParseAddr("127.0.0.1"), 1, time.Second)
		if err == nil || !strings.Contains(err.Error(), "invalid network device name") {
			t.Errorf("Ping(device %q) error = %v, want an invalid name error", dev, err)
		}
	}
	if !validDevice("pppoe-wan") || !validDevice("fifteen-bytes-x") {
		t.Error("valid device names were rejected")
	}
}
