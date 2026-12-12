//go:build !windows

package probe

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

const (
	protoICMPv4 = 1  // protocol number passed to icmp.ParseMessage
	protoICMPv6 = 58 // idem, for ICMPv6
)

// errICMPNotPermitted is returned when the kernel refuses the ICMP socket.
var errICMPNotPermitted = errors.New("unprivileged ICMP is not permitted")

// sockPinger sends echo requests over ICMP sockets. Each field holds the
// network that could be opened for that address family: the unprivileged
// datagram endpoint ("udp4", "udp6") when the kernel allows it, otherwise the
// raw endpoint ("ip4:icmp", "ip6:ipv6-icmp"), or "" when neither works. The
// agent never asks for CAP_NET_RAW (D9); the raw endpoint only opens for a
// process that already has it, such as root outside the service unit.
type sockPinger struct {
	v4, v6 string
}

// NewPinger probes which ICMP endpoints this process may open. It returns nil
// when IPv4 echo is not possible at all.
func NewPinger() Pinger {
	p := &sockPinger{}
	for _, network := range []string{"udp4", "ip4:icmp"} {
		if c, err := icmp.ListenPacket(network, "0.0.0.0"); err == nil {
			c.Close()
			p.v4 = network
			break
		}
	}
	for _, network := range []string{"udp6", "ip6:ipv6-icmp"} {
		if c, err := icmp.ListenPacket(network, "::"); err == nil {
			c.Close()
			p.v6 = network
			break
		}
	}
	if p.v4 == "" {
		return nil
	}
	return p
}

// socketError explains a refused ICMP socket instead of passing on a bare
// "permission denied".
func socketError(err error) error {
	if !errors.Is(err, os.ErrPermission) && !errors.Is(err, syscall.EACCES) && !errors.Is(err, syscall.EPERM) {
		return err
	}
	if runtime.GOOS == "linux" {
		return fmt.Errorf("%w (net.ipv4.ping_group_range does not include this process's group)", errICMPNotPermitted)
	}
	return errICMPNotPermitted
}

// CanPing reports whether an ICMP endpoint of ip's family could be opened.
func (p *sockPinger) CanPing(ip net.IP) bool {
	if ip.To4() != nil {
		return p.v4 != ""
	}
	return p.v6 != ""
}

func (p *sockPinger) Ping(ctx context.Context, ip net.IP, count int, per time.Duration) (int, time.Duration, error) {
	network, listen, v6 := p.v4, "0.0.0.0", false
	family := "IPv4"
	if ip.To4() == nil {
		network, listen, v6 = p.v6, "::", true
		family = "IPv6"
	}
	if network == "" {
		return 0, 0, fmt.Errorf("%s echo is not available on this host", family)
	}
	c, err := icmp.ListenPacket(network, listen)
	if err != nil {
		return 0, 0, socketError(err)
	}
	defer c.Close()

	// A datagram endpoint wants a UDP address, a raw endpoint an IP address.
	var dst net.Addr = &net.IPAddr{IP: ip}
	if strings.HasPrefix(network, "udp") {
		dst = &net.UDPAddr{IP: ip}
	}
	return Echo(ctx, c, dst, v6, count, per)
}

// Echo sends count echo requests over c to dst and waits at most per for each
// reply. c is an ICMP endpoint of dst's family (v6 for ICMPv6) whose reads
// return bare ICMP messages: a datagram endpoint, whose dst is a
// *net.UDPAddr, or a raw one, whose dst is a *net.IPAddr. The caller owns c.
//
// A failed send counts as a lost packet, and avg is the mean round trip of
// the replies received. Replies are matched on a random payload: the kernel
// rewrites the echo ID of datagram endpoints, and a raw endpoint also sees
// replies meant for other processes. When nothing came back and a send
// failed, the error names the last send failure and IsLost reports true for
// it; the packets still count as lost.
func Echo(ctx context.Context, c net.PacketConn, dst net.Addr, v6 bool, count int, per time.Duration) (received int, avg time.Duration, err error) {
	proto := protoICMPv4
	var request, reply icmp.Type = ipv4.ICMPTypeEcho, ipv4.ICMPTypeEchoReply
	if v6 {
		proto = protoICMPv6
		request, reply = ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply
	}
	token := make([]byte, 8)
	if _, err := rand.Read(token); err != nil {
		return 0, 0, err
	}
	id := int(binary.BigEndian.Uint16(token))
	buf := make([]byte, 1500)
	var total time.Duration
	var sendErr error // the last failed send, reported when nothing came back
	for seq := 1; seq <= count && ctx.Err() == nil; seq++ {
		payload := append(append([]byte(nil), token...), byte(seq))
		msg := icmp.Message{Type: request, Code: 0, Body: &icmp.Echo{ID: id, Seq: seq, Data: payload}}
		wb, err := msg.Marshal(nil) // the kernel fills in the ICMPv6 checksum
		if err != nil {
			return received, 0, err
		}
		start := time.Now()
		if _, err := c.WriteTo(wb, dst); err != nil {
			sendErr = sendError(err)
			continue // counts as a lost packet
		}
		deadline := start.Add(per)
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
		for {
			if err := c.SetReadDeadline(deadline); err != nil {
				break
			}
			n, _, err := c.ReadFrom(buf)
			if err != nil {
				break // timed out
			}
			rm, err := icmp.ParseMessage(proto, buf[:n])
			if err != nil || rm.Type != reply {
				continue
			}
			echo, ok := rm.Body.(*icmp.Echo)
			if !ok || !bytes.Equal(echo.Data, payload) {
				continue
			}
			received++
			total += time.Since(start)
			break
		}
	}
	if received == 0 {
		if sendErr != nil {
			return 0, 0, &lostError{sendErr}
		}
		return 0, 0, nil
	}
	return received, total / time.Duration(received), nil
}

// IsLost reports whether err, returned by Echo, only explains why every
// packet was lost: the echo itself ran and the loss is 100%.
func IsLost(err error) bool {
	var lost *lostError
	return errors.As(err, &lost)
}

// sendError drops the addresses a *net.OpError adds ("write ip4
// 0.0.0.0->192.0.2.1: ..."): what is left reads "sendto: network is
// unreachable".
func sendError(err error) error {
	var op *net.OpError
	if errors.As(err, &op) && op.Err != nil {
		return op.Err
	}
	return err
}
