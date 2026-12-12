//go:build linux

package wanping

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/tsix2019/omniviewplus/internal/probe"
)

// sockKind is the kind of ICMP socket this process may open and bind to a
// network device.
type sockKind int

const (
	noSocket sockKind = iota
	dgramSocket
	rawSocket
)

func (k sockKind) String() string {
	switch k {
	case dgramSocket:
		return "datagram"
	case rawSocket:
		return "raw"
	}
	return "none"
}

// devicePinger binds an ICMP socket to the WAN's network device with
// SO_BINDTODEVICE and runs the phase 2 echo loop (probe.Echo) over it.
//
// It prefers the unprivileged datagram endpoint (SOCK_DGRAM/IPPROTO_ICMP,
// allowed by net.ipv4.ping_group_range), which may be bound to a device
// without CAP_NET_RAW since Linux 5.7, and falls back to a raw socket, the
// same order as the ICMP probe (internal/probe sockPinger). The OpenWrt
// service runs as root under procd, where both work. No capability is ever
// requested (D9).
type devicePinger struct {
	v4, v6 sockKind
}

// NewDevicePinger returns a Pinger, or nil when this process can open no ICMP
// socket bound to a device for either address family. Support is checked by
// binding to the loopback device, which every Linux network namespace has.
func NewDevicePinger() Pinger {
	p := &devicePinger{v4: usableKind(false), v6: usableKind(true)}
	if p.v4 == noSocket && p.v6 == noSocket {
		return nil
	}
	return p
}

func usableKind(v6 bool) sockKind {
	for _, k := range []sockKind{dgramSocket, rawSocket} {
		if c, err := listen(k, v6, "lo"); err == nil {
			c.Close()
			return k
		}
	}
	return noSocket
}

// listen opens an ICMP socket of kind k bound to device. Reads return bare
// ICMP messages: the net package strips the IPv4 header of a raw socket.
func listen(k sockKind, v6 bool, device string) (net.PacketConn, error) {
	family, proto := unix.AF_INET, unix.IPPROTO_ICMP
	var local unix.Sockaddr = &unix.SockaddrInet4{}
	if v6 {
		family, proto = unix.AF_INET6, unix.IPPROTO_ICMPV6
		local = &unix.SockaddrInet6{}
	}
	typ := unix.SOCK_RAW
	if k == dgramSocket {
		typ = unix.SOCK_DGRAM
	}
	fd, err := unix.Socket(family, typ|unix.SOCK_CLOEXEC, proto)
	if err != nil {
		return nil, os.NewSyscallError("socket", err)
	}
	if err := unix.SetsockoptString(fd, unix.SOL_SOCKET, unix.SO_BINDTODEVICE, device); err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("bind to device %q: %w", device, os.NewSyscallError("setsockopt", err))
	}
	if k == dgramSocket {
		// As golang.org/x/net/icmp does for "udp4"/"udp6": the kernel picks
		// the echo ID at bind time.
		if err := unix.Bind(fd, local); err != nil {
			unix.Close(fd)
			return nil, os.NewSyscallError("bind", err)
		}
	}
	f := os.NewFile(uintptr(fd), "icmp")
	c, err := net.FilePacketConn(f) // dups the descriptor
	f.Close()
	return c, err
}

// validDevice applies the kernel's rule for network device names
// (dev_valid_name): 1 to 15 bytes, not "." or "..", and no "/", ":" or
// white space. SO_BINDTODEVICE with "" would remove the binding and let the
// echo follow the main routing table, and a longer name would be cut.
func validDevice(name string) bool {
	return name != "" && len(name) < unix.IFNAMSIZ && name != "." && name != ".." &&
		!strings.ContainsAny(name, "/: \t\n\v\f\r\x00")
}

func (p *devicePinger) Ping(ctx context.Context, device string, ip netip.Addr, count int, per time.Duration) (int, time.Duration, error) {
	if !validDevice(device) {
		return 0, 0, fmt.Errorf("invalid network device name %q", device)
	}
	ip = ip.Unmap()
	k, v6, family := p.v4, false, "IPv4"
	if ip.Is6() {
		k, v6, family = p.v6, true, "IPv6"
	}
	if k == noSocket {
		return 0, 0, fmt.Errorf("%s echo is not available on this host", family)
	}
	c, err := listen(k, v6, device)
	if err != nil {
		return 0, 0, err
	}
	defer c.Close()

	// A datagram endpoint wants a UDP address, a raw endpoint an IP address.
	var dst net.Addr = &net.IPAddr{IP: ip.AsSlice()}
	if k == dgramSocket {
		dst = &net.UDPAddr{IP: ip.AsSlice()}
	}
	received, avg, err := probe.Echo(ctx, c, dst, v6, count, per)
	if probe.IsLost(err) {
		// Every send failed, e.g. because the WAN device is down: that is
		// 100% loss, not a socket error.
		return 0, 0, nil
	}
	return received, avg, err
}
