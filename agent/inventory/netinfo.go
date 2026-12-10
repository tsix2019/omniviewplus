package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/agent/internal/nic"
)

// MaxNetInfoBytes is the size limit of the NetInfo message payload.
const MaxNetInfoBytes = 8 << 10

const maxPrivateIPs = 64

type netInfoDoc struct {
	PrivateIPs     []string `json:"private_ips"`
	PublicIP       string   `json:"public_ip,omitempty"`
	PublicIPSource string   `json:"public_ip_source,omitempty"`
}

// iface is the subset of net.Interface this package needs.
type iface struct {
	Name     string
	MAC      string
	MTU      int
	Loopback bool
	Addrs    []string // CIDR notation
}

func systemIfaces() ([]iface, error) {
	sys, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]iface, 0, len(sys))
	for _, i := range sys {
		it := iface{
			Name:     i.Name,
			MAC:      i.HardwareAddr.String(),
			MTU:      i.MTU,
			Loopback: i.Flags&net.FlagLoopback != 0,
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			it.Addrs = append(it.Addrs, a.String())
		}
		out = append(out, it)
	}
	return out, nil
}

// privateIPs returns the RFC 1918 and RFC 4193 addresses of physical
// interfaces, sorted and de-duplicated.
func privateIPs(ifs []iface) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, i := range ifs {
		if i.Loopback || nic.Virtual(i.Name) {
			continue
		}
		for _, a := range i.Addrs {
			p, err := netip.ParsePrefix(a)
			if err != nil {
				continue
			}
			ip := p.Addr().Unmap()
			if !ip.IsPrivate() || seen[ip.String()] {
				continue
			}
			seen[ip.String()] = true
			out = append(out, ip.String())
		}
	}
	sort.Strings(out)
	if len(out) > maxPrivateIPs {
		out = out[:maxPrivateIPs]
	}
	return out
}

// publicIP asks url for this host's public address. The response body must
// be a bare IP address.
func publicIP(ctx context.Context, hc *http.Client, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("public IP lookup: status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return "", err
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(string(b)))
	if err != nil {
		return "", errors.New("public IP lookup: response is not an IP address")
	}
	return ip.String(), nil
}

// NetInfo returns the IP information JSON. The public address is looked up
// only when publicIPURL is non-empty; a failed lookup just omits the field.
func NetInfo(ctx context.Context, publicIPURL string, hc *http.Client) ([]byte, error) {
	ifs, err := systemIfaces()
	if err != nil {
		return nil, err
	}
	doc := netInfoDoc{PrivateIPs: privateIPs(ifs)}
	if publicIPURL != "" {
		if hc == nil {
			hc = http.DefaultClient
		}
		if ip, err := publicIP(ctx, hc, publicIPURL); err == nil {
			doc.PublicIP, doc.PublicIPSource = ip, publicIPURL
		}
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxNetInfoBytes {
		return nil, errors.New("inventory: net info document does not fit in 8KiB")
	}
	return b, nil
}
