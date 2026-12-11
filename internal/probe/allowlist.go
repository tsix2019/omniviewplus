// Package probe executes availability checks for the agent and the hub. Its
// entry point is Runner. Every network target is checked against an
// Allowlist after DNS resolution and the connection goes to the checked
// address only, so that a compromised hub cannot use an agent to scan
// arbitrary targets.
package probe

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

// Probe kinds of phase 1.
const (
	KindHTTP    = "http"
	KindTCP     = "tcp"
	KindProcess = "process"
)

// Allowlist decides whether a probe may touch a target. target is an IP
// address literal or a hostname, without port or scheme.
type Allowlist interface {
	Allowed(kind, target string) bool
}

type list struct {
	any, none, local bool
	prefixes         []netip.Prefix
	hosts            map[string]bool
}

// ParseAllowlist parses an OVP_PROBE_ALLOW value.
func ParseAllowlist(spec string) (Allowlist, error) {
	l := &list{hosts: map[string]bool{}}
	n := 0
	for _, tok := range strings.Split(spec, ",") {
		tok = strings.ToLower(strings.TrimSpace(tok))
		if tok == "" {
			continue
		}
		n++
		switch tok {
		case "any":
			l.any = true
		case "none":
			l.none = true
		case "local":
			l.local = true
		default:
			if strings.Contains(tok, "/") {
				p, err := netip.ParsePrefix(tok)
				if err != nil {
					return nil, fmt.Errorf("probe allowlist: bad CIDR %q", tok)
				}
				if p.Addr().Is4In6() {
					if p.Bits() < 96 {
						return nil, fmt.Errorf("probe allowlist: IPv4-mapped CIDR %q must have a prefix length of at least 96", tok)
					}
					p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
				}
				l.prefixes = append(l.prefixes, p.Masked())
				continue
			}
			if a, err := netip.ParseAddr(tok); err == nil {
				a = a.Unmap()
				l.prefixes = append(l.prefixes, netip.PrefixFrom(a, a.BitLen()))
				continue
			}
			if !validHostname(tok) {
				return nil, fmt.Errorf("probe allowlist: %q is not a CIDR, IP address or hostname", tok)
			}
			l.hosts[strings.TrimSuffix(tok, ".")] = true
		}
	}
	if n == 0 {
		return nil, errors.New("probe allowlist: empty (use none to disable probes)")
	}
	if l.none && n > 1 {
		return nil, errors.New("probe allowlist: none cannot be combined with other entries")
	}
	return l, nil
}

func validHostname(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '.', r == '_':
		default:
			return false
		}
	}
	return true
}

func (l *list) Allowed(kind, target string) bool {
	if kind == KindProcess {
		return true
	}
	if l.none {
		return false
	}
	if l.any {
		return true
	}
	if a, err := netip.ParseAddr(target); err == nil {
		a = a.Unmap().WithZone("")
		if l.local && !CloudMetadata(a) && (a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast()) {
			return true
		}
		for _, p := range l.prefixes {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}
	return l.hosts[strings.TrimSuffix(strings.ToLower(target), ".")]
}

// Ranges that carry cloud credential endpoints (169.254.169.254, 169.254.170.2,
// 169.254.0.23, fd00:ec2::254, fd00:ec2::23, ...). "local" never covers them;
// only an explicit entry or "any" does.
var (
	linkLocalV4 = netip.MustParsePrefix("169.254.0.0/16")
	awsV6Range  = netip.MustParsePrefix("fd00:ec2::/64")
)

// CloudMetadata reports whether a lies in a range that carries cloud
// credential endpoints (169.254.0.0/16, fd00:ec2::/64). IPv4-mapped IPv6
// addresses and zones are ignored. The hub's allowlist uses it too.
func CloudMetadata(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	return linkLocalV4.Contains(a) || awsV6Range.Contains(a)
}
