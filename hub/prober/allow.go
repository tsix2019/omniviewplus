package prober

import (
	"net/netip"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/probe"
)

// Ranges that carry cloud credential endpoints (169.254.169.254,
// 169.254.170.2, fd00:ec2::254, ...). The agent's "local" never covers them;
// on the hub "any" does not either (decision D8).
var (
	linkLocalV4 = netip.MustParsePrefix("169.254.0.0/16")
	awsV6Range  = netip.MustParsePrefix("fd00:ec2::/64")
)

func cloudMetadata(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	return linkLocalV4.Contains(a) || awsV6Range.Contains(a)
}

// hubAllowlist is the OVP_HUB_PROBE_ALLOW list. It differs from the agent's
// in one way: "any" accepts every address except the cloud-metadata ranges,
// which only an explicit CIDR or address entry opens. Host names are always
// checked by the addresses they resolve to.
type hubAllowlist struct {
	list     probe.Allowlist // the whole spec
	any      bool            // the spec contains "any"
	explicit probe.Allowlist // the entries besides "any"; nil if there are none
}

// parseHubAllowlist parses an OVP_HUB_PROBE_ALLOW value. The syntax is the
// agent's (probe.ParseAllowlist).
func parseHubAllowlist(spec string) (probe.Allowlist, error) {
	list, err := probe.ParseAllowlist(spec)
	if err != nil {
		return nil, err
	}
	h := &hubAllowlist{list: list}
	var rest []string
	for _, tok := range strings.Split(spec, ",") {
		switch tok = strings.ToLower(strings.TrimSpace(tok)); tok {
		case "":
		case "any":
			h.any = true
		default:
			rest = append(rest, tok)
		}
	}
	if !h.any {
		return list, nil // "local" already leaves the metadata ranges out
	}
	if len(rest) > 0 {
		if h.explicit, err = probe.ParseAllowlist(strings.Join(rest, ",")); err != nil {
			return nil, err
		}
	}
	return h, nil
}

func (h *hubAllowlist) Allowed(kind, target string) bool {
	if kind == probe.KindProcess {
		return h.list.Allowed(kind, target)
	}
	if a, err := netip.ParseAddr(target); err == nil {
		if cloudMetadata(a) {
			return h.explicit != nil && h.explicit.Allowed(kind, target)
		}
		return true
	}
	// Never by name, even when the name is listed (decision D15): the
	// caller then checks every address it resolves to, so a metadata
	// address opens only through an explicit IP or CIDR entry, not through
	// a name that points there.
	return false
}
