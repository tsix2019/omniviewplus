//go:build windows

package probe

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"syscall"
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
	var cause error // the last failure other than a timeout
	for i := 0; i < count && ctx.Err() == nil; i++ {
		n, _, callErr := procIcmpSendEcho.Call(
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
			// Timed out or unreachable: a lost packet.
			if c := echoFailure(n, callErr, buf.reply.Status); c != nil {
				cause = c
			}
			continue
		}
		received++
		total += time.Duration(buf.reply.RoundTripTime) * time.Millisecond
	}
	if received == 0 {
		if cause != nil {
			return 0, 0, &lostError{cause}
		}
		return 0, 0, nil
	}
	return received, total / time.Duration(received), nil
}

// IP_STATUS values of ICMP_ECHO_REPLY.Status and of GetLastError after a
// failed IcmpSendEcho (ipexport.h).
const (
	ipSuccess      = 0
	ipStatusBase   = 11000
	ipReqTimedOut  = 11010
	ipGeneralFault = 11050
)

var ipStatusTexts = map[uint32]string{
	11001: "reply buffer too small",
	11002: "destination network unreachable",
	11003: "destination host unreachable",
	11004: "destination protocol unreachable",
	11005: "destination port unreachable",
	11006: "no resources",
	11007: "bad option",
	11008: "hardware error",
	11009: "packet too big",
	11011: "bad request",
	11012: "bad route",
	11013: "TTL expired in transit",
	11014: "TTL expired during reassembly",
	11015: "parameter problem",
	11016: "source quench",
	11018: "bad destination",
	11050: "general failure",
}

// echoFailure explains one unanswered IcmpSendEcho call: n is its return
// value, callErr the GetLastError value when n is 0, status the reply's
// Status otherwise. A timeout returns nil, because "100% packet loss" says
// it already.
func echoFailure(n uintptr, callErr error, status uint32) error {
	code := status
	if n == 0 {
		errno, ok := callErr.(syscall.Errno)
		if !ok || errno == 0 {
			return nil
		}
		code = uint32(errno)
		if code < ipStatusBase || code > ipGeneralFault {
			return errno // a Windows error, e.g. ERROR_INVALID_PARAMETER
		}
	}
	switch code {
	case ipSuccess, ipReqTimedOut:
		return nil
	}
	if text, ok := ipStatusTexts[code]; ok {
		return errors.New(text)
	}
	return fmt.Errorf("IP status %d", code)
}
