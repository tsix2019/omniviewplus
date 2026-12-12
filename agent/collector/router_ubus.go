//go:build linux && !ovp_no_router

package collector

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
)

// Shapes follow netifd's ubus.c (network.interface dump), netifd's wireless
// status (network.wireless status), rpcd's iwinfo.c (iwinfo assoclist) and
// the mwan3 rpcd plugin (mwan3 status). Only the fields used here are
// declared, so station MACs, client IPs and host names are never decoded.
// Like the router collector, these parsers are built only on Linux (P3-a).

type ubusRoute struct {
	Target string `json:"target"`
	Mask   int    `json:"mask"`
}

// Addresses are only counted (hasFamily), so their fields are not decoded.
type ubusInterface struct {
	Name string `json:"interface"`
	Up   bool   `json:"up"`
	// Autostart is false after ifdown and for "option auto 0" (netifd's
	// interface_set_down clears it); see takenDown.
	Autostart looseBool   `json:"autostart"`
	L3Device  string      `json:"l3_device"`
	Device    string      `json:"device"`
	IPv4      []struct{}  `json:"ipv4-address"`
	IPv6      []struct{}  `json:"ipv6-address"`
	Routes    []ubusRoute `json:"route"`
}

func parseInterfaceDump(b []byte) ([]ubusInterface, error) {
	var doc struct {
		Interface []ubusInterface `json:"interface"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("network.interface dump: %w", err)
	}
	return doc.Interface, nil
}

// hasDefaultRoute reports an active IPv4 or IPv6 default route. netifd only
// lists routes while the interface is up.
func (i ubusInterface) hasDefaultRoute() bool {
	for _, r := range i.Routes {
		if r.Mask == 0 && (r.Target == "0.0.0.0" || r.Target == "::") {
			return true
		}
	}
	return false
}

// takenDown reports an interface that is down on purpose: ifdown, or not
// started at boot. Without the autostart field it is not assumed.
func (i ubusInterface) takenDown() bool {
	return !i.Up && i.Autostart.set && !i.Autostart.v
}

// pingDevice is the network device pings are bound to: the layer 3 device
// (e.g. pppoe-wan), else the configured device.
func (i ubusInterface) pingDevice() (string, bool) {
	dev := i.L3Device
	if dev == "" {
		dev = i.Device
	}
	return dev, ifnameOK(dev)
}

// hasFamily reports whether the interface has an address of addr's family.
func (i ubusInterface) hasFamily(addr netip.Addr) bool {
	if addr.Unmap().Is4() {
		return len(i.IPv4) > 0
	}
	return len(i.IPv6) > 0
}

// ifnameOK accepts the device names ubus may hand us: 1 to 15 bytes (Linux
// interface names are at most 15), a letter or digit first, then letters,
// digits and "._+-". Aliases such as "@wan" are not real devices and are
// rejected. This is stricter than the kernel's rule, which wanping applies
// again before binding.
func ifnameOK(s string) bool {
	if len(s) == 0 || len(s) > 15 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		alnum := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !alnum && (i == 0 || (c != '.' && c != '_' && c != '+' && c != '-')) {
			return false
		}
	}
	return true
}

type wifiAP struct {
	Radio, SSID, Ifname string
}

// parseWirelessStatus returns the access points that are set up (they have
// an ifname), sorted by radio and ifname.
func parseWirelessStatus(b []byte) ([]wifiAP, error) {
	var doc map[string]struct {
		Interfaces []struct {
			Ifname string `json:"ifname"`
			Config struct {
				Mode string `json:"mode"`
				SSID string `json:"ssid"`
			} `json:"config"`
		} `json:"interfaces"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("network.wireless status: %w", err)
	}
	var out []wifiAP
	for radio, r := range doc {
		for _, i := range r.Interfaces {
			if i.Config.Mode != "ap" || !ifnameOK(i.Ifname) {
				continue
			}
			out = append(out, wifiAP{Radio: radio, SSID: i.Config.SSID, Ifname: i.Ifname})
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Radio != out[b].Radio {
			return out[a].Radio < out[b].Radio
		}
		return out[a].Ifname < out[b].Ifname
	})
	return out, nil
}

// parseAssocCount counts the stations of an iwinfo assoclist reply. Each
// station is decoded into an empty struct: none of its fields are read.
func parseAssocCount(b []byte) (int, error) {
	var doc struct {
		Results []struct{} `json:"results"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return 0, fmt.Errorf("iwinfo assoclist: %w", err)
	}
	return len(doc.Results), nil
}

// The mwan3 rpcd plugin prints a bare nan (or -nan) when its state files are
// empty, which is not JSON. Such values become null.
var nanRE = regexp.MustCompile(`(:\s*)-?(?:nan|inf)\b`)

func sanitizeUbusJSON(b []byte) []byte {
	// ReplaceAllStringFunc is linked anyway; ReplaceAll with "${1}" would
	// add the template expansion code to every Linux binary.
	return []byte(nanRE.ReplaceAllStringFunc(string(b), func(m string) string {
		return m[:strings.IndexAny(m, "-ni")] + "null" // keep ":" and the spaces
	}))
}

// looseBool accepts true/false, 1/0 and their quoted forms (older mwan3
// versions use numbers). Anything else leaves it unset.
type looseBool struct{ set, v bool }

func (l *looseBool) UnmarshalJSON(b []byte) error {
	switch strings.Trim(string(b), `"`) {
	case "true", "1":
		l.set, l.v = true, true
	case "false", "0":
		l.set, l.v = true, false
	}
	return nil
}

// parseMwan3Status maps every interface mwan3 manages and has enabled to
// whether mwan3 reports it online. An interface without track_ip has the
// status "notracking": mwan3 uses it whenever it is up without checking
// it, so it is neither online nor offline in mwan3's own terms and is left
// out (wan.up still reports its state).
func parseMwan3Status(b []byte) (map[string]bool, error) {
	var doc struct {
		Interfaces map[string]struct {
			Enabled looseBool `json:"enabled"`
			Status  string    `json:"status"`
		} `json:"interfaces"`
	}
	if err := json.Unmarshal(sanitizeUbusJSON(b), &doc); err != nil {
		return nil, fmt.Errorf("mwan3 status: %w", err)
	}
	out := map[string]bool{}
	for name, i := range doc.Interfaces {
		if i.Status == "disabled" || i.Status == "notracking" || (i.Enabled.set && !i.Enabled.v) {
			continue
		}
		out[name] = i.Status == "online"
	}
	return out, nil
}

// parseUbusList turns the output of "ubus list" into a set of object paths.
func parseUbusList(b []byte) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		if s := strings.TrimSpace(line); s != "" {
			out[s] = true
		}
	}
	return out
}

// countLeases counts the leases in a dnsmasq lease file. Only the number of
// lines is used; their content (MAC, IP, host name) is never parsed.
func countLeases(b []byte) int {
	n := 0
	for _, line := range bytes.Split(b, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || bytes.HasPrefix(line, []byte("duid ")) {
			continue
		}
		n++
	}
	return n
}
