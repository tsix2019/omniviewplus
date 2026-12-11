package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync/atomic"
)

// Resolver is the part of *net.Resolver the guard needs.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

type dialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

var errBlocked = errors.New("blocked by agent allowlist")

// errNoAddresses is wrapped by the error for a host name that resolved to
// no address.
var errNoAddresses = errors.New("no addresses")

// guard is a dialer that resolves the host itself, checks every resolved
// address against the allowlist, and connects only to address literals it
// has checked. Because the name is never handed to the underlying dialer, a
// second DNS answer cannot redirect the connection (DNS rebinding).
type guard struct {
	allow   Allowlist
	kind    string
	res     Resolver
	dial    dialFunc
	blocked atomic.Bool
}

func (g *guard) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}

	var ips []netip.Addr
	byName := false
	if ip, perr := netip.ParseAddr(host); perr == nil {
		ips = []netip.Addr{ip}
	} else {
		ips, err = g.res.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("%w for %s", errNoAddresses, host)
		}
		byName = g.allow.Allowed(g.kind, host)
	}

	if !byName {
		kept := make([]netip.Addr, 0, len(ips))
		for _, ip := range ips {
			if g.allow.Allowed(g.kind, ip.Unmap().WithZone("").String()) {
				kept = append(kept, ip)
			}
		}
		ips = kept
	}
	if len(ips) == 0 {
		g.blocked.Store(true)
		return nil, errBlocked
	}

	var last error
	for _, ip := range ips {
		conn, derr := g.dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if derr == nil {
			return conn, nil
		}
		last = derr
	}
	return nil, last
}
