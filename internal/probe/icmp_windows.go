//go:build windows

package probe

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modIphlpapi         = windows.NewLazySystemDLL("iphlpapi.dll")
	procIcmpCreateFile  = modIphlpapi.NewProc("IcmpCreateFile")
	procIcmpSendEcho    = modIphlpapi.NewProc("IcmpSendEcho")
	procIcmpCloseHandle = modIphlpapi.NewProc("IcmpCloseHandle")
)

// ipOptionInformation mirrors IP_OPTION_INFORMATION.
type ipOptionInformation struct {
	TTL         uint8
	TOS         uint8
	Flags       uint8
	OptionsSize uint8
	OptionsData uintptr
}

// icmpEchoReply mirrors ICMP_ECHO_REPLY.
type icmpEchoReply struct {
	Address       uint32
	Status        uint32 // 0 is IP_SUCCESS
	RoundTripTime uint32 // milliseconds
	DataSize      uint16
	Reserved      uint16
	Data          uintptr
	Options       ipOptionInformation
}

type winPinger struct{}

// NewPinger returns a Pinger backed by IcmpSendEcho, or nil when the function
// is not exported by iphlpapi.dll. It needs no special privilege.
func NewPinger() Pinger {
	if procIcmpCreateFile.Find() != nil || procIcmpSendEcho.Find() != nil || procIcmpCloseHandle.Find() != nil {
		return nil
	}
	return winPinger{}
}

// CanPing reports whether ip is IPv4: IcmpSendEcho has no IPv6 (that would
// be Icmp6SendEcho2, which this agent does not use).
func (winPinger) CanPing(ip net.IP) bool { return ip.To4() != nil }

func (winPinger) Ping(ctx context.Context, ip net.IP, count int, per time.Duration) (int, time.Duration, error) {
	ip4 := ip.To4()
	if ip4 == nil {
		return 0, 0, errors.New("IPv6 targets are not supported on Windows")
	}
	h, _, callErr := procIcmpCreateFile.Call()
	if windows.Handle(h) == windows.InvalidHandle {
		return 0, 0, fmt.Errorf("IcmpCreateFile: %w", callErr)
	}
	defer procIcmpCloseHandle.Call(h)

	// IPAddr holds the address in network byte order; on little-endian
	// Windows that is the four bytes read as a little-endian integer.
	dst := binary.LittleEndian.Uint32(ip4)
	payload := []byte("omniviewplus ping")
	// The reply buffer must hold one ICMP_ECHO_REPLY, the echoed payload and
	// 8 more bytes for an ICMP error message.
	var buf struct {
		reply icmpEchoReply
		data  [64]byte
	}
	timeoutMS := uint32(per / time.Millisecond)
	if timeoutMS == 0 {
		timeoutMS = 1
	}

	received := 0
	var total time.Duration
	for i := 0; i < count && ctx.Err() == nil; i++ {
		n, _, _ := procIcmpSendEcho.Call(
			h,
			uintptr(dst),
			uintptr(unsafe.Pointer(&payload[0])),
			uintptr(len(payload)),
			0, // no IP options
			uintptr(unsafe.Pointer(&buf)),
			unsafe.Sizeof(buf),
			uintptr(timeoutMS),
		)
		if n == 0 || buf.reply.Status != 0 {
			continue // timed out or unreachable: a lost packet
		}
		received++
		total += time.Duration(buf.reply.RoundTripTime) * time.Millisecond
	}
	if received == 0 {
		return 0, 0, nil
	}
	return received, total / time.Duration(received), nil
}
